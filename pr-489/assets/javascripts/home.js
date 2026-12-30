/* The recorded run on the home page. */
(function () {
  var d = document, run = d.getElementById("run"), keyed = run.querySelectorAll("[data-k]");

  /* Point at a line of the file or at its effect, and both come to the front. */
  function show(k) {
    keyed.forEach(function (e) { e.classList.toggle("on", e.dataset.k === k) });
    if (k) run.dataset.on = k; else delete run.dataset.on;
  }
  keyed.forEach(function (e) {
    e.addEventListener("pointerenter", function () { show(e.dataset.k) });
    e.addEventListener("pointerleave", function () {
      var f = d.activeElement;
      show(f && f.matches(".file .cl:focus-visible") ? f.dataset.k : "");
    });
    e.addEventListener("focus", function () { show(e.dataset.k) });
    e.addEventListener("blur", function () { show("") });
  });

  /* A block that scrolls sideways can be reached with the keyboard. */
  function reach() {
    d.querySelectorAll(".yml").forEach(function (e) {
      if (e.scrollWidth > e.clientWidth) e.tabIndex = 0; else e.removeAttribute("tabindex");
    });
  }
  reach();
  addEventListener("resize", reach);

  /* The run draws itself once. */
  if ("IntersectionObserver" in window && !matchMedia("(prefers-reduced-motion:reduce)").matches) {
    run.classList.add("wait");
    var io = new IntersectionObserver(function (es) {
      if (es[0].isIntersecting) { io.disconnect(); run.classList.replace("wait", "draw") }
    }, {threshold: .1});
    io.observe(run);
  }
})();
