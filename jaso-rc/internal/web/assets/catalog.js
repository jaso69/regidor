// Filtro y memoria del acordeón de la página de catálogo. Con decenas de
// marcas y modelos, desplegarlo todo es ruido: aquí se busca a texto libre y
// se recuerda qué categorías dejó abiertas el integrador.
//
// Cada nodo del árbol (categoría, marca, fila de modelo) lleva un data-search
// con el texto por el que se le puede encontrar; ver catalog.html.
(function () {
  var input = document.getElementById("cat-filter");
  if (!input) return; // no estamos en /ui/catalog

  var cats = Array.prototype.slice.call(document.querySelectorAll("details.cat-block"));
  var KEY = "jaso-rc.catalog.open";
  var saved = null; // estado de apertura previo al filtro, para restaurarlo

  restore();
  cats.forEach(function (cat) {
    cat.addEventListener("toggle", function () {
      // Mientras se filtra, la apertura la decide el filtro y no el usuario.
      if (!saved) remember();
    });
  });

  input.addEventListener("input", function () {
    var q = input.value.trim().toLowerCase();

    if (!q) {
      cats.forEach(function (cat, i) {
        show(cat);
        each(cat, ".brand-block", show);
        each(cat, "tbody tr", show);
        if (saved) cat.open = saved[i];
      });
      saved = null;
      return;
    }
    if (!saved) saved = cats.map(function (cat) { return cat.open; });

    cats.forEach(function (cat) {
      var catHit = matches(cat, q);
      var anyBrand = false;

      each(cat, ".brand-block", function (brand) {
        var brandHit = catHit || matches(brand, q);
        var anyRow = false;
        each(brand, "tbody tr", function (row) {
          var rowHit = brandHit || matches(row, q);
          toggle(row, rowHit);
          anyRow = anyRow || rowHit;
        });
        toggle(brand, brandHit || anyRow);
        anyBrand = anyBrand || brandHit || anyRow;
      });

      var hit = catHit || anyBrand;
      toggle(cat, hit);
      cat.open = hit; // lo que coincide se abre solo; el resto desaparece
    });
  });

  function matches(el, q) {
    return (el.getAttribute("data-search") || "").toLowerCase().indexOf(q) !== -1;
  }
  function each(root, sel, fn) {
    Array.prototype.forEach.call(root.querySelectorAll(sel), fn);
  }
  function show(el) { el.hidden = false; }
  function toggle(el, visible) { el.hidden = !visible; }

  function remember() {
    var open = cats.filter(function (c) { return c.open; })
                   .map(function (c) { return c.dataset.cat; });
    try { localStorage.setItem(KEY, JSON.stringify(open)); } catch (e) { /* modo privado */ }
  }
  function restore() {
    var open;
    try { open = JSON.parse(localStorage.getItem(KEY) || "[]"); } catch (e) { return; }
    if (!Array.isArray(open)) return;
    cats.forEach(function (cat) {
      if (open.indexOf(cat.dataset.cat) !== -1) cat.open = true;
    });
  }
})();
