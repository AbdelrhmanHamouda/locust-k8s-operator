/* What changes the text of a page: colours in code, places where long names break, and the
   tables on a phone. The footer loads it, right below the text, so that it runs before the
   page is drawn and nothing jumps. */
(function () {
  var d = document;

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
          if (m && /^["':]?$/.test(word.slice(0, m.index))) {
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

  /* Room behind the first line of a block, where the copy button lies */
  d.querySelectorAll(".md-typeset .highlight>pre>code").forEach(function (c) {
    if (c.closest(".recording")) return;
    var walk = d.createTreeWalker(c, NodeFilter.SHOW_TEXT), node = walk.nextNode();
    while (node && node.data.indexOf("\n") < 0) node = walk.nextNode();
    if (!node) return;
    node.splitText(node.data.indexOf("\n"));
    node.after(mark("", "room"));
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
    if (names.length < 3) {
      /* Two columns become a list only where they are too wide for the phone. */
      if (innerWidth > 700 || table.offsetWidth <= table.parentNode.clientWidth) return;
      table.dataset.two = "";
    }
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
