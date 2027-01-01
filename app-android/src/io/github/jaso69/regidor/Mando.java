package io.github.jaso69.regidor;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.webkit.JsResult;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.util.Arrays;
import java.util.Locale;
import java.util.regex.Pattern;

/**
 * El mando de una sala a pantalla completa: la página /p del equipo de la sala, sin navegador
 * alrededor. La conexión la guarda la página, como en un navegador; aquí solo se guarda la dirección.
 */
public class Mando extends Activity {
    /** Un nombre o una IPv4, con puerto o sin él. Nada de rutas ni de usuario@. */
    private static final Pattern DIRECCION = Pattern.compile("[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(:[0-9]{1,5})?");
    private static final Pattern CODIGO = Pattern.compile("[A-Z0-9]{8}");
    private static final long REINTENTO_MS = 4000;
    /** La demostración va dentro de la aplicación: este nombre no existe en ninguna red. */
    private static final String DEMO = "demostracion.invalid";

    private final Handler reloj = new Handler(Looper.getMainLooper());
    private final Runnable reintento = () -> cargar(null);
    private SharedPreferences ajustes;
    private FrameLayout raiz;
    private WebView web;
    private View aviso;
    /** La carga en curso ha fallado: onPageFinished llega igual, y no hay que enseñar la página de error de Android. */
    private boolean fallo;
    private boolean demo;

    @Override
    @SuppressWarnings("deprecation")
    protected void onCreate(Bundle estado) {
        super.onCreate(estado);
        ajustes = getSharedPreferences("regidor", MODE_PRIVATE);
        // Un mando de pared no se apaga entre clase y clase.
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        raiz = new FrameLayout(this);
        raiz.setBackgroundColor(getColor(R.color.fondo));
        raiz.setOnApplyWindowInsetsListener((v, i) -> {
            margenes(i);
            // Ya descontados: si le llegan también a la página, deja el hueco dos veces.
            return Build.VERSION.SDK_INT >= 30 ? WindowInsets.CONSUMED : i.consumeSystemWindowInsets();
        });
        setContentView(raiz);
        crearWeb();
        if (!conectarDesde(getIntent())) empezar();
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        conectarDesde(i);
    }

    @Override
    public void onWindowFocusChanged(boolean conFoco) {
        super.onWindowFocusChanged(conFoco);
        if (conFoco) pantallaCompleta();
    }

    @Override
    protected void onDestroy() {
        reloj.removeCallbacksAndMessages(null);
        web.destroy();
        super.onDestroy();
    }

    private void empezar() {
        if (direccion() == null) pedirDireccion(null);
        else cargar(null);
    }

    /** Español para quien tiene la tablet en español o en otra lengua de España; para los demás, inglés. Como la página. */
    private static String tr(String es, String en) {
        return Arrays.asList("es", "ca", "gl", "eu", "ast", "an").contains(Locale.getDefault().getLanguage()) ? es : en;
    }

    private String direccion() {
        return ajustes.getString("direccion", null);
    }

    /** Viene de la página del QR. Cualquier página puede abrir un enlace así: cambiar de sala se pregunta. */
    private boolean conectarDesde(Intent i) {
        Uri u = i.getData();
        if (u == null || !Intent.ACTION_VIEW.equals(i.getAction()) || !u.isHierarchical()) return false;
        // Al girar o volver, Android repite el mismo Intent: el código ya está gastado.
        setIntent(new Intent(this, Mando.class));
        if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return false;
        String dir = u.getQueryParameter("dir"), codigo = u.getQueryParameter("codigo");
        if (dir == null || codigo == null || !DIRECCION.matcher(dir).matches() || !CODIGO.matcher(codigo).matches()) return false;
        if (direccion() == null || direccion().equals(dir)) {
            conectar(dir, codigo);
            return true;
        }
        new AlertDialog.Builder(this)
                .setMessage(tr("Esta tablet está conectada a " + direccion() + ". ¿Cambiarla a " + dir + "?",
                        "This tablet is connected to " + direccion() + ". Change it to " + dir + "?"))
                .setPositiveButton(tr("Cambiar", "Change"), (d, n) -> conectar(dir, codigo))
                .setNegativeButton(tr("Cancelar", "Cancel"), null)
                .show();
        return false;
    }

    private void conectar(String dir, String codigo) {
        ajustes.edit().putString("direccion", dir).apply();
        cargar(codigo);
    }

    private void cargar(String codigo) {
        reloj.removeCallbacks(reintento);
        fallo = false;
        demo = false;
        // Solo con distinta almohadilla no recargaría, y la página de antes puede no ser la del mando.
        if (codigo != null) web.loadUrl("about:blank");
        web.loadUrl("http://" + direccion() + "/p" + (codigo == null ? "" : "#" + codigo));
    }

    private void cargarDemo() {
        reloj.removeCallbacks(reintento);
        fallo = false;
        demo = true;
        web.loadUrl("https://" + DEMO + "/index.html");
    }

    private static boolean deLaDemo(Uri u) {
        return "https".equals(u.getScheme()) && DEMO.equals(u.getAuthority());
    }

    /** Un fichero de la demostración. Lo que no esté tampoco se busca en la red. */
    private WebResourceResponse ficheroDemo(String ruta) {
        String tipo = ruta.endsWith(".html") ? "text/html" : ruta.endsWith(".js") ? "text/javascript"
                : ruta.endsWith(".css") ? "text/css" : ruta.endsWith(".woff2") ? "font/woff2" : "application/octet-stream";
        try {
            return new WebResourceResponse(tipo, tipo.startsWith("text/") ? "utf-8" : null, getAssets().open("demo" + ruta));
        } catch (IOException e) {
            return new WebResourceResponse("text/plain", "utf-8", 404, "Not Found", null, new ByteArrayInputStream(new byte[0]));
        }
    }

    private boolean deLaSala(Uri u) {
        return direccion() != null && "http".equals(u.getScheme()) && direccion().equalsIgnoreCase(u.getAuthority());
    }

    @SuppressLint("SetJavaScriptEnabled")
    private void crearWeb() {
        web = new WebView(this);
        web.setBackgroundColor(getColor(R.color.fondo));
        web.setVerticalScrollBarEnabled(false);
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        // Mantener pulsado es un gesto del mando, no un menú de copiar.
        web.setOnLongClickListener(v -> true);
        web.setHapticFeedbackEnabled(false);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setTextZoom(100);
        s.setUserAgentString(s.getUserAgentString() + " RegidorApp/" + version());
        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                if (demo && deLaDemo(r.getUrl())) {
                    if ("/salir".equals(r.getUrl().getPath())) empezar();
                    return true;
                }
                return !deLaSala(r.getUrl());
            }

            @Override
            public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) {
                return deLaDemo(r.getUrl()) ? ficheroDemo(r.getUrl().getPath()) : null;
            }

            @Override
            public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
                if (r.isForMainFrame()) sinRespuesta();
            }

            @Override
            public void onReceivedHttpError(WebView v, WebResourceRequest r, WebResourceResponse e) {
                if (r.isForMainFrame()) sinRespuesta();
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                Uri u = Uri.parse(url);
                if (!fallo && (demo ? deLaDemo(u) : deLaSala(u))) quitarAviso();
            }

            @Override
            public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
                raiz.removeView(web);
                web.destroy();
                crearWeb();
                empezar();
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            // Sin esto pone «La página http://192.168… dice».
            @Override
            public boolean onJsConfirm(WebView v, String url, String texto, JsResult r) {
                new AlertDialog.Builder(Mando.this)
                        .setMessage(texto)
                        .setPositiveButton(tr("Sí", "Yes"), (d, n) -> r.confirm())
                        .setNegativeButton(tr("Cancelar", "Cancel"), (d, n) -> r.cancel())
                        .setOnCancelListener(d -> r.cancel())
                        .show();
                return true;
            }
        });
        raiz.addView(web, 0, new FrameLayout.LayoutParams(-1, -1));
    }

    private String version() {
        try {
            return getPackageManager().getPackageInfo(getPackageName(), 0).versionName;
        } catch (android.content.pm.PackageManager.NameNotFoundException e) {
            return "0";
        }
    }

    // --- lo que se ve cuando no hay mando ---

    private void sinRespuesta() {
        fallo = true;
        reloj.removeCallbacks(reintento);
        reloj.postDelayed(reintento, REINTENTO_MS);
        // Reintenta solo: no se redibuja en cada intento, que parpadearía.
        if (aviso != null && "sin-respuesta".equals(aviso.getTag())) return;
        LinearLayout c = caja(tr("No se encuentra el equipo de la sala", "The room computer cannot be found"),
                tr("Tiene que estar encendido, y la tablet en su misma red. Se conectará sola en cuanto responda.\n\n", "It must be on, and the tablet on the same network. It will connect by itself as soon as it responds.\n\n") + direccion());
        c.addView(boton(tr("Cambiar de sala", "Change room"), () -> pedirDireccion(direccion())));
        ponerAviso(c, "sin-respuesta");
    }

    private void pedirDireccion(String actual) {
        reloj.removeCallbacks(reintento);
        LinearLayout c = caja(tr("Conectar esta tablet", "Connect this tablet"),
                tr("En el equipo de la sala, abre Regidor y entra en Tablets. Apunta con la cámara de esta tablet al código que sale y elige «Abrir en la aplicación».\n\n¿No tiene cámara? Escribe la dirección que aparece junto al código:", "On the room computer, open Regidor and go to Tablets. Point this tablet's camera at the code shown and choose “Open in the app”.\n\nNo camera? Type the address shown next to the code:"));
        EditText e = new EditText(this);
        e.setHint("192.168.1.20");
        e.setText(actual == null ? "" : actual);
        e.setSingleLine(true);
        e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        e.setImeOptions(EditorInfo.IME_ACTION_GO | EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        Runnable seguir = () -> {
            // Se copia tal cual de la pantalla: con http:// o con /p detrás también vale.
            String d = e.getText().toString().trim().replaceFirst("(?i)^http://", "").replaceFirst("/.*$", "");
            if (!DIRECCION.matcher(d).matches()) {
                e.setError(tr("Es como 192.168.1.20", "It looks like 192.168.1.20"));
                return;
            }
            ajustes.edit().putString("direccion", d).apply();
            getSystemService(android.view.inputmethod.InputMethodManager.class).hideSoftInputFromWindow(e.getWindowToken(), 0);
            aviso.setTag("cargando");
            cargar(null);
        };
        e.setOnEditorActionListener((v, id, ev) -> {
            seguir.run();
            return true;
        });
        c.addView(e, new LinearLayout.LayoutParams(-1, -2));
        c.addView(boton(tr("Seguir", "Continue"), seguir));
        c.addView(boton(tr("Probar sin equipo", "Try without a computer"), () -> {
            getSystemService(android.view.inputmethod.InputMethodManager.class).hideSoftInputFromWindow(e.getWindowToken(), 0);
            cargarDemo();
        }));
        ponerAviso(c, "direccion");
    }

    private LinearLayout caja(String titulo, String texto) {
        LinearLayout c = new LinearLayout(this);
        c.setOrientation(LinearLayout.VERTICAL);
        c.setPadding(dp(24), dp(24), dp(24), dp(24));
        c.addView(letrero(titulo, 22, Color.WHITE));
        TextView t = letrero(texto, 16, 0xff98a2b0);
        t.setPadding(0, dp(12), 0, dp(12));
        c.addView(t);
        return c;
    }

    private TextView letrero(String texto, int sp, int color) {
        TextView t = new TextView(this);
        t.setText(texto);
        t.setTextSize(sp);
        t.setTextColor(color);
        return t;
    }

    private Button boton(String texto, Runnable accion) {
        Button b = new Button(this);
        b.setText(texto);
        b.setAllCaps(false);
        b.setTextSize(17);
        b.setMinHeight(dp(52));
        b.setOnClickListener(v -> accion.run());
        return b;
    }

    private void ponerAviso(View contenido, String cual) {
        quitarAviso();
        // En un móvil apaisado, o con el teclado abierto, no cabe entero.
        ScrollView v = new ScrollView(this);
        v.addView(contenido);
        v.setTag(cual);
        aviso = v;
        web.setVisibility(View.INVISIBLE);
        int ancho = Math.min(dp(520), getResources().getDisplayMetrics().widthPixels);
        raiz.addView(v, new FrameLayout.LayoutParams(ancho, -2, Gravity.CENTER));
        pantallaCompleta();
    }

    private void quitarAviso() {
        if (aviso != null) raiz.removeView(aviso);
        aviso = null;
        web.setVisibility(View.VISIBLE);
    }

    private int dp(int n) {
        return Math.round(n * getResources().getDisplayMetrics().density);
    }

    // --- pantalla completa ---

    @SuppressWarnings("deprecation")
    private void pantallaCompleta() {
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            WindowInsetsController c = raiz.getWindowInsetsController();
            if (c == null) return;
            c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            c.hide(WindowInsets.Type.systemBars());
        } else {
            raiz.setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        }
    }

    /** Deja sitio a la cámara de la pantalla y al teclado. */
    @SuppressWarnings("deprecation")
    private void margenes(WindowInsets i) {
        if (Build.VERSION.SDK_INT >= 30) {
            Insets m = i.getInsets(WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
            raiz.setPadding(m.left, m.top, m.right, m.bottom);
        } else {
            // Las barras están escondidas: lo que quede abajo es el teclado.
            raiz.setPadding(0, 0, 0, i.getSystemWindowInsetBottom());
        }
    }
}
