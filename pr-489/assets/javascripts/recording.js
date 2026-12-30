/* Plays a recorded terminal session. The page has the whole text as a code block, and
   data-times has the second at which each command was entered or each line printed.
   Without JavaScript, or if less motion is preferred, the text is simply there. */
document.querySelectorAll(".recording").forEach(function (box) {
  var d = document, code = box.querySelector("pre > code"), typing = 14, longest = 1100;
  var times = box.dataset.times.split(" ").map(Number);

  /* One element for each line */
  var html = code.innerHTML.replace(/\n((?:<\/span>)+)/g, "$1\n").replace(/\n$/, "");
  code.innerHTML = html.split("\n").map(function (line) {
    return '<span class="ln' + (/^(<[^>]*>)*# /.test(line) ? " note" : "") + '">' + (line || " ")
      .replace(/\bSucceeded\b/, '<b class="ok">$&</b>').replace(/\bFailed\b/, '<b class="bad">$&</b>') + "</span>";
  }).join("");
  var lines = Array.from(code.children), caret = d.createElement("i");
  caret.className = "caret";
  code.append(caret);

  /* When each line appears in the playback. Commands are typed, long waits are cut. */
  var at = 0, before = 0, previous = "", n = 0;
  var steps = lines.map(function (line) {
    var text = line.textContent, more = / \\$/.test(previous), typed = /^[$#] /.test(text) || more;
    var real = more ? before : times[n++], from = at;
    if (!typed) at += Math.min((real - before) * 1000, longest);
    else if (!more) at += n > 1 ? 900 : 300;
    var step = { line: line, real: real, was: before, from: from, at: at, chars: typed ? text.length : 0 };
    if (typed) at += text.length * typing;
    step.end = at;
    before = real;
    previous = text;
    return step;
  });
  var end = at + 600;

  var head = d.createElement("div"), clock = d.createElement("span"), button = d.createElement("button");
  head.className = "rec-head";
  head.append(box.dataset.title, clock, button);
  button.type = "button";
  box.prepend(head);

  function show(now) {
    var last = steps[steps.length - 1], real = last.real, row = lines.length, column = 0;
    steps.some(function (step, i) {
      var hidden = now < step.at, part = now < step.end && !hidden ? Math.floor((now - step.at) / typing) : -1;
      step.line.style.visibility = hidden ? "hidden" : "";
      step.line.style.clipPath = part < 0 ? "" : "inset(0 calc(100% - " + part + "ch) 0 0)";
      if (row < lines.length) return false;
      if (hidden) {
        row = i;
        real = step.was + (step.real - step.was) * Math.max(0, now - step.from) / (step.at - step.from || 1);
      } else if (part >= 0) { row = i; column = part; real = step.real }
      return false;
    });
    caret.hidden = now >= end;
    caret.style.top = Math.min(row, lines.length - 1) * 22 + "px";
    caret.style.left = column + "ch";
    var time = Math.floor(real / 60) + ":" + String(Math.floor(real % 60)).padStart(2, "0");
    if (clock.textContent !== time) clock.textContent = time;
  }

  var now = end, started = 0, frame = 0;
  function name() { button.textContent = frame ? "Pause" : now < end ? "Continue" : "Play" }
  function stop() { cancelAnimationFrame(frame); frame = 0; name() }
  function tick(t) {
    now = Math.min(end, t - started);
    show(now);
    if (now < end) frame = requestAnimationFrame(tick);
    else stop();
  }
  function play() {
    if (now >= end) now = 0;
    started = performance.now() - now;
    frame = requestAnimationFrame(tick);
    name();
  }
  button.addEventListener("click", function () { frame ? stop() : play() });
  show(end);
  name();

  /* Starts by itself once, when it comes into view */
  if (!("IntersectionObserver" in window) || matchMedia("(prefers-reduced-motion:reduce)").matches) return;
  var watch = new IntersectionObserver(function (entries) {
    if (!entries[0].isIntersecting) return;
    watch.disconnect();
    play();
  }, { threshold: .6 });
  watch.observe(box);
});
