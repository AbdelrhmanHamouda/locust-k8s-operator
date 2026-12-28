/* What the pages need on top of the scripts of the theme. */
(function () {
  var d = document, $ = function (s) { return d.querySelector(s) };

  if (!window.alert$) return; /* The script of the theme is missing, see main.html */

  /* The switch. The theme stores the choice, and sets the scheme on the body. */
  $("#scheme").addEventListener("click", function () {
    var now = d.body.dataset.mdColorScheme;
    $('[name=__palette]:not([data-md-color-scheme="' + now + '"])').click();
  });

  /* Search buttons besides the one in the header */
  d.querySelectorAll("[data-search]").forEach(function (b) {
    b.addEventListener("click", function () {
      var drawer = $("#__drawer");
      if (drawer.checked) drawer.click();
      $("#__search").click();
    });
  });

  /* The open menu covers the page, so the keyboard stays out of the page. */
  var wide = matchMedia("(min-width:1220px)"), drawer = $("#__drawer");
  function cover() {
    d.querySelectorAll(".md-content,.home,.foot").forEach(function (e) { e.inert = drawer.checked && !wide.matches });
  }
  drawer.addEventListener("change", cover);
  wide.addEventListener("change", cover);

  /* What scrolls sideways can be reached with the keyboard, has a name, and fades out where
     it goes on. The theme makes code reachable. */
  function reach() {
    d.querySelectorAll(".md-code__nav").forEach(function (e) { e.setAttribute("role", "none") }); /* one button is no navigation */
    d.querySelectorAll(".diagram,.md-typeset__scrollwrap,.md-typeset pre>code").forEach(function (e) {
      var scrolls = e.scrollWidth > e.clientWidth + 1, code = e.matches("code"), title;
      if (!scrolls && !e.dataset.scrolls) return;
      e.dataset.scrolls = scrolls || "";
      if (code) {
        title = e.closest(".highlight").querySelector(".filename");
        e.setAttribute("role", "group");
        e.setAttribute("aria-label", title ? title.textContent : "Code");
        return;
      }
      if (scrolls) e.tabIndex = 0; else e.removeAttribute("tabindex");
      e.setAttribute("role", "group");
      e.setAttribute("aria-label", e.matches(".diagram") ? "Diagram" : "Table");
      e.onscroll = function () { e.classList.toggle("more-right", e.scrollLeft + e.clientWidth < e.scrollWidth - 2) };
      e.onscroll();
    });
  }
  reach();
  addEventListener("load", reach); /* the theme adds buttons and frames around tables later */
  addEventListener("resize", reach);

  /* The search draws itself out of reach of site.css. Give it the type of the site. */
  d.addEventListener("focusin", function (e) {
    var root = e.target.shadowRoot;
    if (!root || !root.adoptedStyleSheets || root.adoptedStyleSheets.length) return;
    var css = new CSSStyleSheet();
    css.replaceSync("dialog[class]{--letter-spacing:-.1px}h2,h3,h4{font-weight:590}code{font-family:var(--md-code-font-family);letter-spacing:0}");
    root.adoptedStyleSheets = [css];
  });

  /* A copy button shows a tick for two seconds. The theme copies, and announces it. */
  var pressed, words = JSON.parse($("#__config").textContent).translations, copied = words["clipboard.copied"];
  d.addEventListener("click", function (e) {
    pressed = e.target.closest("[data-clipboard-target],[data-md-copy-url]") || pressed;
  }, true);
  /* The theme says that code was copied even if the browser refused. */
  var exec = d.execCommand, refused;
  d.execCommand = function () { return !(refused = !exec.apply(d, arguments)) };
  window.alert$.subscribe(function (message) {
    var b = pressed;
    if (refused && message === copied) { refused = false; return window.alert$.next(words["clipboard.error"]) }
    $(".md-dialog").classList.toggle("spoken", message === copied);
    if (!b || message !== copied) return;
    b.classList.add("copied");
    clearTimeout(b.timer);
    b.timer = setTimeout(function () { b.classList.remove("copied") }, 2000);
  });
})();
