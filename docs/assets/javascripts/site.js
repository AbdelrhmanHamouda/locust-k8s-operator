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

  /* The highlighter leaves the names of commands, their options and numbers as plain
     text. Mark them, so that the theme for code can colour them. */
  var part = /(--?[a-z][\w-]*)|(\d+(?:\.\d+)?(?:%|[a-z]{1,2})?)(?=["']?$)/i;
  function mark(text, name) {
    var s = d.createElement("span");
    s.className = name;
    s.textContent = text;
    return s;
  }
  d.querySelectorAll(".highlight:is(.language-bash,.language-console,.language-yaml)").forEach(function (block) {
    var yaml = block.matches(".language-yaml"), first = true, escaped = false, node;
    var walk = d.createTreeWalker(block, NodeFilter.SHOW_TEXT), nodes = [];
    while ((node = walk.nextNode())) nodes.push(node);
    nodes.forEach(function (node) {
      var text = node.data, in_ = node.parentNode, kind = in_.className;
      if (kind === "no" && /^\s*#/.test(text)) { in_.className = "c1"; return }
      if (!yaml && kind === "s") { /* a line of a heredoc, mostly YAML */
        in_.innerHTML = in_.innerHTML
          .replace(/^(\s*(?:- )?)([\w./-]+)(:)(?=\s|$)/gm, '$1<span class="nt">$2</span><span class="p">$3</span>')
          .replace(/(^|\s)(#.*)$/gm, '$1<span class="c1">$2</span>');
        return;
      }
      if (yaml ? !/^(l |no$|s$|nv$)/.test(kind) : /^(c1|s|s1|go|said|filename)$/.test(kind)) {
        first = first || /\n$/.test(text);
        return;
      }
      if (kind === "nb" || kind === "nv") {
        if (kind === "nb" && first) in_.classList.add("cmd-name");
        if (text[0] === "$") in_.classList.add("var");
        if (!yaml) { first = false; return }
      }
      if (kind === "prompt" || kind === "gp" || /^\s*(\||\|\||&&|;|\$?\()\s*$/.test(text)) { first = true; return }
      var out = d.createDocumentFragment();
      text.split(/(\s+)/).forEach(function (word) {
        if (/^\s/.test(word)) {
          if (/\n/.test(word) && !escaped) first = true;
        } else if (word) {
          var m = part.exec(word);
          if (!yaml && first && /^[\w./]/.test(word)) {
            out.append(mark(word, "cmd-name"));
            first = false;
            return;
          }
          if (m && /^["']?$/.test(word.slice(0, m.index))) {
            out.append(word.slice(0, m.index), mark(m[0], m[1] ? "flag" : "num"), word.slice(m.index + m[0].length));
            return;
          }
        }
        out.append(word);
      });
      escaped = /\\\s*$/.test(text);
      if (/\S/.test(text)) first = false;
      node.replaceWith(out);
    });
  });

  /* Code breaks between words, or in a long name after a dot, a slash or an underscore, but not after a hyphen. */
  d.querySelectorAll(".md-typeset :not(pre)>code").forEach(function (c) {
    var text = c.textContent;
    if (/^\S{1,30}$/.test(text)) { c.classList.add("whole"); return }
    if (c.children.length) return;
    c.textContent = "";
    text.split(/(\s+)/).forEach(function (word) {
      (word.length > 30 ? word.match(/[^./=_]*[./=_]+|[^./=_]+/g) : [word]).forEach(function (part, i) {
        if (i) c.append(d.createElement("wbr"));
        c.append(part.length < 35 && /\S/.test(part) ? mark(part, "whole") : part);
      });
    });
  });

  /* A diagram keeps a readable size on a phone, and scrolls. */
  d.querySelectorAll(".mermaid").forEach(function (m) {
    var box = d.createElement("div");
    box.className = "diagram";
    m.replaceWith(box);
    box.append(m);
  });

  /* The names of the columns, for tables that become a list on a phone. The roles keep
     them tables for a screen reader. */
  d.querySelectorAll(".md-typeset table:not([class])").forEach(function (table) {
    var names = Array.from(table.querySelectorAll("thead th"), function (th) { return th.textContent });
    if (names.length < 3) return;
    table.setAttribute("role", "table");
    table.querySelectorAll("thead,tbody").forEach(function (g) { g.setAttribute("role", "rowgroup") });
    table.querySelectorAll("tr").forEach(function (r) { r.setAttribute("role", "row") });
    table.querySelectorAll("th").forEach(function (c) { c.setAttribute("role", "columnheader") });
    table.querySelectorAll("tbody tr").forEach(function (row) {
      Array.from(row.cells).forEach(function (cell, i) {
        cell.setAttribute("role", "cell");
        cell.dataset.column = names[i];
        var value = d.createElement("div");
        value.append.apply(value, Array.from(cell.childNodes));
        cell.append(value);
        cell.classList.toggle("none", /^\s*-?\s*$/.test(value.textContent));
      });
    });
  });
})();
