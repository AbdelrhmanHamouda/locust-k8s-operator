"""Checks the thresholds of a LocustTest when Locust ends."""

# The Locust Kubernetes operator puts this file into the master pod and loads it
# before the test script. It has to work with Locust 2.11.0 and Python 3.8, and it
# must never raise an exception into Locust.

import json
import logging
import math
import os
import signal

import gevent
import locust.log
from locust import events
from locust.runners import MasterRunner
from locust.stats import calculate_response_time_percentile

VERSION = 1

# The exit code if a limit is exceeded or the test itself had a problem.
EXIT_FAILED = 1
# The exit code if this script could not do its work. The operator knows it.
EXIT_NOT_EVALUATED = 70

# Kubernetes keeps 4096 bytes per container, and 12 KiB for the whole pod, of which
# each container gets the same share. This is the share in a pod with nine containers.
MAX_RESULT_BYTES = 1365
MAX_USER_BYTES = 4096

THIS_FILE = os.path.abspath(__file__)
# Written by the operator. The file follows the annotation of the pod, so somebody
# can change it during the test. The operator compares the results with the limits of
# the Job itself.
CONFIG_FILE = os.path.join(os.path.dirname(THIS_FILE), "thresholds.json")
RESULT_FILE = "/dev/termination-log"

PERCENTILES = {"p50": 0.5, "p95": 0.95, "p99": 0.99}

# The exit code that this script decided on, and the result if it could be written. A
# second signal can make Locust fire the quitting event again. Listeners of the test
# script then run again too, and can replace both.
_decided = None
_written = None

# Whether Kubernetes, or somebody else, told the master to stop. Locust then exits as
# if the test had ended, but the results are those of a part of it.
_terminated = False


def to_number(value):
    value = float(value)
    if not math.isfinite(value) or value < 0:
        raise ValueError("Locust reported the value %r" % value)
    return value


def read_config():
    with open(CONFIG_FILE, encoding="utf-8") as f:
        config = json.load(f)
    if config["version"] != VERSION:
        raise ValueError("unknown version %r" % config["version"])
    return config


def read_limits(config):
    limits = {}
    for name, limit in config["limits"].items():
        if name != "failureRatio" and name not in PERCENTILES:
            raise ValueError("unknown threshold %r" % name)
        limits[name] = to_number(limit)
    if not limits:
        raise ValueError("no thresholds")
    return limits


def user_exit_code(environment):
    """The exit code that the test script set, as the process would return it."""
    code = environment.process_exit_code
    if not code:
        return 0
    return (int(code) & 0xFF if isinstance(code, int) else 0) or EXIT_FAILED


def response_time(total, percentile):
    """The percentile in milliseconds, or None if no request had a response time."""
    timed = total.num_requests - total.num_none_requests
    if not timed:
        return None  # Locust says 0
    if not total.num_none_requests:
        return to_number(total.get_response_time_percentile(percentile))
    # Before 2.46.2, Locust counts the requests without a time as fast ones
    return to_number(calculate_response_time_percentile(total.response_times, timed, percentile))


def evaluate(environment, limits, user_code, terminated):
    total = environment.stats.total
    result = {
        "requests": int(total.num_requests),
        "failures": int(total.num_failures),
        "failureRatio": min(1.0, to_number(total.fail_ratio)),
        "requestsPerSecond": round(to_number(total.total_rps), 2),
    }
    for name, percentile in PERCENTILES.items():
        result[name] = response_time(total, percentile)
    result["exceptions"] = len(environment.runner.exceptions)
    # An exception in an event listener or a greenlet of the master
    result["masterException"] = bool(getattr(locust.log, "unhandled_greenlet_exception", False))

    failed = (
        any(result[name] is None or result[name] > limit for name, limit in limits.items())
        or terminated
        or not result["requests"]
        or result["exceptions"]
        or result["masterException"]
    )
    result["exitCode"] = user_code or (EXIT_FAILED if failed else 0)
    return result


def read_user_message():
    """What the test script wrote to the result file. Kubernetes keeps the end."""
    try:
        with open(RESULT_FILE, "rb") as f:
            f.seek(0, os.SEEK_END)
            f.seek(max(0, f.tell() - MAX_USER_BYTES))
            text = f.read(MAX_USER_BYTES)
    except OSError:
        return ""
    return " ".join(text.decode("utf-8", "replace").split())


def encode(result):
    """The result as JSON. Shortens the free text until it fits."""
    result = dict(result)
    while True:
        data = json.dumps(result, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8", "replace")
        excess = len(data) - MAX_RESULT_BYTES
        if excess <= 0:
            return data
        longest = max(("error", "userMessage"), key=lambda name: len(result.get(name, "")))
        # One character takes up to 6 bytes
        result[longest] = result[longest][: -max(1, excess // 6)]


def write_result(data):
    """Returns whether it worked."""
    try:
        with open(RESULT_FILE, "wb") as f:
            f.write(data)
    except OSError:
        logging.exception("The result of the thresholds could not be written")
        return False
    return True


def check(environment):
    """Writes the result file. Returns the exit code of the process and the result."""
    user_code = 0
    terminated = _terminated
    try:
        user_code = user_exit_code(environment)
        outcome = evaluate(environment, read_limits(read_config()), user_code, terminated)
    except Exception as e:
        logging.exception("The thresholds could not be evaluated")
        outcome = {"error": "%s: %s" % (type(e).__name__, e), "exitCode": user_code or EXIT_NOT_EVALUATED}

    result = {"version": VERSION, "userExitCode": user_code, "terminated": terminated}
    result.update(outcome)
    message = read_user_message()
    if message:
        result["userMessage"] = message
    data = encode(result)
    logging.info("Result of the thresholds: %s", data.decode("utf-8"))
    if not write_result(data):
        return user_code or EXIT_NOT_EVALUATED, None
    return result["exitCode"], data


@events.quitting.add_listener
def on_quitting(environment, **_kwargs):
    """Decides the exit code when Locust ends."""
    # Locust fires this event in reverse order, so listeners of the test script
    # have already run.
    global _decided, _written
    if not isinstance(environment.runner, MasterRunner):
        return
    if _decided is None:
        try:
            _decided, _written = check(environment)
        except Exception:
            logging.exception("The thresholds could not be evaluated")
            _decided = EXIT_NOT_EVALUATED
    elif _written is not None:
        write_result(_written)
    environment.process_exit_code = _decided


def on_sigterm():
    global _terminated
    _terminated = True


@events.init.add_listener
def watch_sigterm(environment, **_kwargs):
    """Notices a SIGTERM. The handler of Locust itself still runs."""
    try:
        if isinstance(environment.runner, MasterRunner):
            gevent.signal_handler(signal.SIGTERM, on_sigterm)
    except Exception:
        logging.exception("The script of the operator cannot notice a SIGTERM")


@events.init.add_listener
def on_init(environment, **_kwargs):
    """Hides this script from the users of Locust."""
    # Locust shows the name of the first file in its web page and its reports, and
    # sends the files to workers that ask for them. Both should only see the files
    # of the user.
    try:
        options = environment.parsed_options
        own, _, others = options.locustfile.partition(",")
        if others and os.path.abspath(own) == THIS_FILE:
            options.locustfile = others
        # Older versions of Locust do not have this list
        files = getattr(environment, "parsed_locustfiles", None) or others.split(",")
        files = [f.strip() for f in files if os.path.abspath(f) != THIS_FILE]
        if not files:
            return
        if getattr(environment, "parsed_locustfiles", None):
            environment.parsed_locustfiles = files
        if environment.locustfile == os.path.basename(THIS_FILE) or (not environment.locustfile and len(files) == 1):
            environment.locustfile = os.path.basename(files[0])
    except Exception:
        logging.debug("Could not hide the script of the operator", exc_info=True)
