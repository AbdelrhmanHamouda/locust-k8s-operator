"""Tests for locust_operator_thresholds.py that do not need Locust."""

# TestScript in script_test.go runs them. The argument is a directory with the
# script as the operator would mount it.

import ast
import importlib.util
import json
import logging
import os
import signal
import sys
import tempfile
import types
import unittest

SCRIPT = os.path.join(sys.argv.pop(1), "locust_operator_thresholds.py")
CONFIG = os.path.join(os.path.dirname(SCRIPT), "thresholds.json")


class Hook:
    def __init__(self):
        """Starts without listeners."""
        self.listeners = []

    def add_listener(self, listener):
        self.listeners.append(listener)
        return listener

    def fire(self, **kwargs):
        for listener in reversed(self.listeners):
            listener(**kwargs)


class MasterRunner:
    def __init__(self):
        """Starts without exceptions."""
        self.exceptions = {}


class WorkerRunner:
    exceptions = {}


def calculate_response_time_percentile(response_times, num_requests, percent):
    """As in all supported versions of Locust."""
    processed = 0
    for response_time in sorted(response_times, reverse=True):
        processed += response_times[response_time]
        if num_requests - processed <= int(num_requests * percent):
            return response_time
    return 0


class Total:
    num_requests = 1000
    num_none_requests = 0
    num_failures = 10
    fail_ratio = 0.01
    total_rps = 12.3456
    percentiles = {0.5: 100, 0.95: 500, 0.99: 900}
    response_times = {100: 500, 500: 450, 900: 50}

    def get_response_time_percentile(self, percentile):
        return self.percentiles[percentile]


class ScriptTest(unittest.TestCase):
    def setUp(self):
        logging.disable(logging.CRITICAL)
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.result = os.path.join(self.directory.name, "termination-log")
        open(self.result, "w").close()

        self.locust = types.ModuleType("locust")
        self.locust.log = types.ModuleType("locust.log")
        self.locust.log.unhandled_greenlet_exception = False
        self.locust.runners = types.ModuleType("locust.runners")
        self.locust.runners.MasterRunner = MasterRunner
        self.locust.stats = types.ModuleType("locust.stats")
        self.locust.stats.calculate_response_time_percentile = calculate_response_time_percentile
        self.locust.events = types.SimpleNamespace(init=Hook(), quitting=Hook())
        self.signals = {}
        self.gevent = types.ModuleType("gevent")
        self.gevent.signal_handler = self.signals.__setitem__
        for module in (self.locust, self.locust.log, self.locust.runners, self.locust.stats, self.gevent):
            sys.modules[module.__name__] = module

        spec = importlib.util.spec_from_file_location("locust_operator_thresholds", SCRIPT)
        self.script = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.script)
        self.script.RESULT_FILE = self.result

        self.total = Total()
        self.environment = types.SimpleNamespace(
            runner=MasterRunner(), stats=types.SimpleNamespace(total=self.total), process_exit_code=None
        )

    def quit(self, config=None, **limits):
        config = config or {"version": 1, "limits": limits}
        with open(CONFIG, "w") as f:
            json.dump(config, f)
        self.locust.events.quitting.fire(environment=self.environment)
        try:
            with open(self.result, "rb") as f:
                data = f.read()
        except OSError:
            return None
        self.assertLessEqual(len(data), 1365)
        result = json.loads(data.decode("utf-8"))
        self.assertEqual(result["version"], 1)
        self.assertEqual(result["exitCode"], self.environment.process_exit_code)
        return result

    def expect(self, code, **limits):
        result = self.quit(**limits)
        self.assertEqual(self.environment.process_exit_code, code)
        return result

    def test_old_python(self):
        with open(SCRIPT, encoding="utf-8") as f:
            # pylint does not know this argument, which is there since Python 3.8
            tree = ast.parse(f.read(), feature_version=(3, 8))  # pylint: disable=unexpected-keyword-arg
        self.assertTrue(tree.body)

    def test_equal_to_the_limits(self):
        result = self.expect(0, p50=100, p95=500, p99=900, failureRatio=0.01)
        self.assertEqual(
            result,
            {
                "version": 1,
                "userExitCode": 0,
                "terminated": False,
                "requests": 1000,
                "failures": 10,
                "failureRatio": 0.01,
                "requestsPerSecond": 12.35,
                "p50": 100,
                "p95": 500,
                "p99": 900,
                "exceptions": 0,
                "masterException": False,
                "exitCode": 0,
            },
        )

    def test_failed_requests_without_a_limit(self):
        self.total.fail_ratio = 1.0
        self.expect(0, p95=500)

    def test_above_a_limit(self):
        for limits in ({"p50": 99}, {"p95": 499.9}, {"p99": 1}, {"failureRatio": 0.0099}, {"p50": 1000, "p95": 1}):
            with self.subTest(limits):
                self.setUp()
                self.expect(1, **limits)

    def test_no_requests(self):
        self.total.num_requests = 0
        self.expect(1, p95=500)

    def test_no_response_times(self):
        self.total.num_none_requests, self.total.response_times = 1000, {}
        self.assertIsNone(self.expect(1, p95=500)["p95"])
        self.setUp()
        self.total.num_none_requests, self.total.response_times = 1000, {}
        result = self.expect(0, failureRatio=0.01)
        self.assertEqual([result[name] for name in ("p50", "p95", "p99")], [None] * 3)

    def test_some_requests_without_a_response_time(self):
        # As Locust before 2.46.2 counts them
        self.total.percentiles = {0.5: 0, 0.95: 100, 0.99: 2000}
        self.total.num_none_requests, self.total.response_times = 750, {100: 225, 2000: 25}
        result = self.expect(1, p95=500)
        self.assertEqual([result[name] for name in ("p50", "p95", "p99")], [100, 2000, 2000])

    def test_response_time_of_zero(self):
        self.total.percentiles, self.total.response_times = {0.5: 0, 0.95: 0, 0.99: 1}, {0: 980, 1: 20}
        self.assertEqual(self.expect(0, p50=1)["p50"], 0)

    def test_sigterm(self):
        self.locust.events.init.fire(environment=self.environment)
        self.signals[signal.SIGTERM]()
        self.assertTrue(self.expect(1, p95=500)["terminated"])

        self.setUp()
        self.locust.events.init.fire(environment=self.environment)
        self.signals[signal.SIGTERM]()
        self.environment.process_exit_code = 3
        self.assertTrue(self.expect(3, p95=500)["terminated"])

        self.setUp()
        self.locust.events.init.fire(environment=self.environment)
        self.signals[signal.SIGTERM]()
        self.assertTrue(self.expect(70, p95="fast")["terminated"])

    def test_sigterm_after_the_end(self):
        self.locust.events.init.fire(environment=self.environment)
        self.assertEqual(list(self.signals), [signal.SIGTERM])
        first = self.expect(0, p95=500)
        self.signals[signal.SIGTERM]()
        self.assertEqual(self.expect(0, p95=500), first)

    def test_sigterm_cannot_be_watched(self):
        self.gevent.signal_handler = lambda *_: 1 / 0
        self.locust.events.init.fire(environment=self.environment)
        self.assertFalse(self.expect(0, p95=500)["terminated"])

    def test_exceptions(self):
        self.environment.runner.exceptions = {1: {}, 2: {}}
        self.assertEqual(self.expect(1, p95=500)["exceptions"], 2)

    def test_exception_in_the_master(self):
        self.locust.log.unhandled_greenlet_exception = True
        self.assertTrue(self.expect(1, p95=500)["masterException"])

    def test_exit_code_of_the_user(self):
        for code, want in ((3, 3), (True, 1), (-1, 255), (256, 1), ("failed", 1), (0, 0), (False, 0)):
            with self.subTest(code):
                self.setUp()
                self.environment.process_exit_code = code
                self.assertEqual(self.expect(want, p95=500)["userExitCode"], want)

    def test_listener_of_the_user_runs_first(self):
        def listener(environment, **_):
            environment.process_exit_code = 0

        self.locust.events.quitting.add_listener(listener)
        self.expect(1, p95=1)
        # Locust can fire the event again
        self.expect(1, p95=1)
        self.assertNotIn("userMessage", self.quit(p95=1))

    def test_second_event(self):
        def listener(environment, **_):
            environment.process_exit_code = 0
            with open(self.result, "w") as f:
                f.write("my own text")

        self.locust.events.quitting.add_listener(listener)
        first = self.expect(1, p95=1)
        self.assertEqual(first["userMessage"], "my own text")
        self.assertEqual(self.expect(1, p95=1), first)

        # Nothing reaches Locust if the file can no longer be written
        self.script.RESULT_FILE = self.directory.name
        self.locust.events.quitting.fire(environment=self.environment)
        self.assertEqual(self.environment.process_exit_code, 1)

    def test_long_figures(self):
        self.total.num_requests = self.total.num_failures = 10**15
        self.total.fail_ratio = 0.09743589743589744
        self.total.total_rps = 1234567890.123456
        self.total.percentiles = dict.fromkeys((0.5, 0.95, 0.99), 123456789.12345678)
        self.locust.log.unhandled_greenlet_exception = True
        self.environment.runner.exceptions = range(10**9)
        self.expect(1, p95=500)
        self.assertLess(os.path.getsize(self.result), 400)

    def test_message_of_the_user(self):
        with open(self.result, "w", encoding="utf-8") as f:
            f.write(' the "checkout"\n is slöw\n')
        self.assertEqual(self.expect(0, p95=500)["userMessage"], 'the "checkout" is slöw')

    def test_long_message_of_the_user(self):
        for text in ("a", '"', "\x00", "ü", "日本", "😀", "\udcff"):
            with self.subTest(repr(text)):
                self.setUp()
                with open(self.result, "wb") as f:
                    f.write((text * 100000).encode("utf-8", "surrogateescape"))
                self.assertGreater(len(self.expect(0, p95=500)["userMessage"]), 180)

    def test_worker(self):
        self.environment.runner = WorkerRunner()
        self.locust.events.init.fire(environment=self.environment)
        self.assertFalse(self.signals)
        with open(self.result, "w") as f:
            f.write("untouched")
        self.locust.events.quitting.fire(environment=self.environment)
        self.assertIsNone(self.environment.process_exit_code)
        with open(self.result) as f:
            self.assertEqual(f.read(), "untouched")

    def test_result_cannot_be_written(self):
        self.result = self.script.RESULT_FILE = os.path.join(self.directory.name, "missing", "termination-log")
        self.assertIsNone(self.expect(70, p95=500))
        self.setUp()
        self.result = self.script.RESULT_FILE = os.path.join(self.directory.name, "missing", "termination-log")
        self.environment.process_exit_code = 3
        self.assertIsNone(self.expect(3, p95=500))

    def test_bad_limits(self):
        for limits in ({}, {"p95": "fast"}, {"p95": None}, {"p95": float("nan")}, {"p95": -1}, {"p75": 1}, {1: 1}):
            with self.subTest(limits):
                self.setUp()
                result = self.quit({"version": 1, "limits": limits})
                self.assertEqual(self.environment.process_exit_code, 70)
                self.assertIn("Error: ", result["error"])

    def test_bad_figures(self):
        class Broken(Total):
            def get_response_time_percentile(self, percentile):
                raise RuntimeError("x" * 100000)

        for total in (Broken(), types.SimpleNamespace(), None):
            self.setUp()
            self.environment.stats.total = total
            self.assertIn("Error: ", self.expect(70, p95=500)["error"])
        for value in (None, float("nan"), float("inf"), -1):
            self.setUp()
            self.total.percentiles = {0.5: value, 0.95: value, 0.99: value}
            self.assertIn("Error: ", self.expect(70, p95=500)["error"])

    def test_nothing_reaches_locust(self):
        self.script.read_config = self.script.encode = lambda *_: 1 / 0
        self.locust.events.quitting.fire(environment=self.environment)
        self.assertEqual(self.environment.process_exit_code, 70)
        self.locust.events.init.fire(environment=None)

    def test_hides_itself(self):
        name = os.path.basename(SCRIPT)
        new = types.SimpleNamespace(
            locustfile=name,
            parsed_locustfiles=[SCRIPT, "/src/a.py", "/src/b.py"],
            parsed_options=types.SimpleNamespace(locustfile=SCRIPT + ",/src"),
        )
        self.locust.events.init.fire(environment=new, runner=None, web_ui=None)
        self.assertEqual(new.locustfile, "a.py")
        self.assertEqual(new.parsed_locustfiles, ["/src/a.py", "/src/b.py"])
        self.assertEqual(new.parsed_options.locustfile, "/src")

        for files, want in (("/src/a.py", "a.py"), ("/src/a.py,/src/b.py", None)):
            old = types.SimpleNamespace(
                locustfile=None, parsed_options=types.SimpleNamespace(locustfile=SCRIPT + "," + files)
            )
            self.locust.events.init.fire(environment=old)
            self.assertEqual(old.locustfile, want)
            self.assertEqual(old.parsed_options.locustfile, files)
            self.assertFalse(hasattr(old, "parsed_locustfiles"))


if __name__ == "__main__":
    unittest.main()
