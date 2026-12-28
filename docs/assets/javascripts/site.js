/* What the pages need on top of the scripts of the theme. */
(function () {
  var d = document, $ = function (s) { return d.querySelector(s) };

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

  /* The search draws itself out of reach of site.css. Give it the type of the site. */
  d.addEventListener("focusin", function (e) {
    var root = e.target.shadowRoot;
    if (!root || !root.adoptedStyleSheets || root.adoptedStyleSheets.length) return;
    var css = new CSSStyleSheet();
    css.replaceSync("dialog[class]{--letter-spacing:-.1px}h2,h3,h4{font-weight:590}code{font-family:var(--md-code-font-family);letter-spacing:0}");
    root.adoptedStyleSheets = [css];
  });

  /* A copy button shows a tick for two seconds. The theme copies, and announces it. */
  var pressed, copied = JSON.parse($("#__config").textContent).translations["clipboard.copied"];
  d.addEventListener("click", function (e) {
    pressed = e.target.closest("[data-clipboard-target],[data-md-copy-url]") || pressed;
  }, true);
  window.alert$.subscribe(function (message) {
    var b = pressed;
    $(".md-dialog").classList.toggle("spoken", message === copied);
    if (!b || message !== copied) return;
    b.classList.add("copied");
    clearTimeout(b.timer);
    b.timer = setTimeout(function () { b.classList.remove("copied") }, 2000);
  });
})();
