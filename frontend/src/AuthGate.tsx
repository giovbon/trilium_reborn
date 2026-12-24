import { createSignal, onSettled, Show } from "solid-js";
import App from "./App";
import { api } from "./api";

type GatePhase = "checking" | "login" | "app" | "error";

export default function AuthGate() {
  const [phase, setPhase] = createSignal<GatePhase>("checking");
  const [authEnabled, setAuthEnabled] = createSignal(false);
  const [password, setPassword] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");

  async function checkStatus() {
    setError("");
    setPhase("checking");
    try {
      const status = await api.authStatus();
      setAuthEnabled(status.enabled);
      setPhase(!status.enabled || status.authenticated ? "app" : "login");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Não foi possível conectar ao servidor.");
      setPhase("error");
    }
  }

  async function submitLogin(event: SubmitEvent) {
    event.preventDefault();
    if (busy()) return;

    setBusy(true);
    setError("");
    try {
      await api.login(password());
      setPassword("");
      setAuthEnabled(true);
      setPhase("app");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Não foi possível entrar.");
    } finally {
      setBusy(false);
    }
  }

  async function logout() {
    if (busy()) return;
    setBusy(true);
    setError("");
    try {
      await api.logout();
      setPassword("");
      setPhase("login");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Não foi possível encerrar a sessão.");
    } finally {
      setBusy(false);
    }
  }

  const requireLogin = () => {
    setAuthEnabled(true);
    setPassword("");
    setError("Sua sessão expirou. Entre novamente para continuar.");
    setPhase("login");
  };

  onSettled(() => {
    window.addEventListener("notes-core:auth-required", requireLogin);
    void checkStatus();
    return () => window.removeEventListener("notes-core:auth-required", requireLogin);
  });

  return (
    <Show
      when={phase() === "app"}
      fallback={
        <main class="auth-screen">
          <section class="auth-card" aria-labelledby="auth-title">
            <div class="auth-brand-mark" aria-hidden="true">N</div>
            <p class="auth-eyebrow">ESPAÇO PESSOAL</p>
            <h1 id="auth-title">Notes Core</h1>
            <Show when={phase() === "checking"}>
              <p class="auth-description">Verificando acesso…</p>
              <div class="auth-loading" role="status" aria-label="Verificando acesso" />
            </Show>
            <Show when={phase() === "login"}>
              <p class="auth-description">Digite sua senha para acessar suas notas.</p>
              <form class="auth-form" onSubmit={submitLogin}>
                <label for="auth-password">Senha</label>
                <input
                  id="auth-password"
                  type="password"
                  autocomplete="current-password"
                  required
                  autofocus
                  value={password()}
                  onInput={(event) => setPassword(event.currentTarget.value)}
                  placeholder="Sua senha de acesso"
                />
                <Show when={error()}>
                  <p class="auth-error" role="alert">{error()}</p>
                </Show>
                <button class="button button-primary auth-submit" type="submit" disabled={busy() || password().length === 0}>
                  {busy() ? "Entrando…" : "Entrar"}
                </button>
              </form>
            </Show>
            <Show when={phase() === "error"}>
              <p class="auth-description">Não foi possível verificar sua sessão.</p>
              <p class="auth-error" role="alert">{error()}</p>
              <button class="button button-primary auth-submit" type="button" onClick={() => void checkStatus()}>
                Tentar novamente
              </button>
            </Show>
            <p class="auth-footnote">Suas notas permanecem armazenadas neste servidor.</p>
          </section>
        </main>
      }
    >
      <App onLogout={authEnabled() ? logout : undefined} />
    </Show>
  );
}
