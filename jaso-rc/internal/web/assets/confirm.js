// Confirmación de acciones destructivas con un <dialog> nativo, en vez del
// alert del navegador. Un formulario pide confirmación con:
//
//   <form method="post" action="..." data-confirm="¿Borrar el equipo x?"
//         data-confirm-ok="Borrar">
//
// El diálogo se maqueta en layout.html y se reutiliza para todos.
(function () {
  var dialog = document.getElementById("confirm-dialog");
  var text = document.getElementById("confirm-text");
  var okBtn = document.getElementById("confirm-ok");
  var pending = null; // formulario en espera de confirmación

  // Navegador sin <dialog>: se degrada al confirm() del navegador antes que
  // dejar pasar un borrado sin preguntar.
  var native = dialog && typeof dialog.showModal === "function";

  document.addEventListener("submit", function (ev) {
    var form = ev.target;
    var msg = form.getAttribute("data-confirm");
    if (!msg) return;

    ev.preventDefault();
    if (!native) {
      if (window.confirm(msg)) submit(form);
      return;
    }
    pending = form;
    text.textContent = msg;
    okBtn.textContent = form.getAttribute("data-confirm-ok") || (document.documentElement.lang === "en" ? "Confirm" : "Confirmar");
    // returnValue sobrevive entre aperturas: sin limpiarlo, un Esc tras una
    // confirmación previa se leería como "ok" y ejecutaría la acción.
    dialog.returnValue = "";
    dialog.showModal();
  });

  if (!native) return;

  // close cubre los tres finales: Confirmar, Cancelar y Esc (returnValue "").
  dialog.addEventListener("close", function () {
    var form = pending;
    pending = null;
    if (form && dialog.returnValue === "ok") submit(form);
  });

  // submit() no vuelve a disparar el evento 'submit', así que no reentra aquí.
  // El navegador ya validó el formulario al dispararlo (required, accept…).
  function submit(form) {
    form.submit();
  }
})();
