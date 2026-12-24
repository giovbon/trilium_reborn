#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$ROOT/backend"
FRONTEND_DIR="$ROOT/frontend"
RUN_DIR="$ROOT/.run"
AUTH_ENV_FILE="$RUN_DIR/auth.env"
DATA_DIR="$ROOT/data"
DB_PATH="${NOTES_DB:-$DATA_DIR/notes.db}"
BACKEND_ADDR="127.0.0.1:8080"
FRONTEND_URL="http://localhost:5173"
BACKEND_URL="http://127.0.0.1:8080"

BACKEND_PID=""
FRONTEND_PID=""

log() { printf '\033[1;32m[notes-core]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[notes-core]\033[0m %s\n' "$*" >&2; }
fail() { printf '\033[1;31m[notes-core] ERRO:\033[0m %s\n' "$*" >&2; exit 1; }

stop_process_tree() {
  local parent="$1"
  local child
  while IFS= read -r child; do
    [[ -n "$child" ]] && stop_process_tree "$child"
  done < <(ps -o pid= --ppid "$parent" 2>/dev/null || true)
  kill "$parent" 2>/dev/null || true
}

cleanup() {
  local status=$?
  trap - EXIT INT TERM
  if [[ -n "$FRONTEND_PID" ]]; then
    stop_process_tree "$FRONTEND_PID"
    wait "$FRONTEND_PID" 2>/dev/null || true
  fi
  if [[ -n "$BACKEND_PID" ]]; then
    kill "$BACKEND_PID" 2>/dev/null || true
    wait "$BACKEND_PID" 2>/dev/null || true
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

require_command() {
  command -v "$1" >/dev/null 2>&1 || fail "Comando '$1' não encontrado. Instale-o e execute novamente."
}

version_ge() {
  # Compare dotted numeric versions using sort -V (available on Ubuntu/WSL).
  [[ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n1)" == "$2" ]]
}

require_command go
require_command node
require_command npm
require_command curl
require_command sort
require_command ps
require_command ss
require_command readlink
require_command tr
require_command cut
require_command grep
require_command od
require_command wc

GO_VERSION="$(go env GOVERSION | sed 's/^go//')"
NODE_VERSION="$(node --version | sed 's/^v//')"
version_ge "$GO_VERSION" "1.23.0" || fail "Go 1.23+ é necessário (encontrado: $GO_VERSION)."
version_ge "$NODE_VERSION" "22.12.0" || fail "Node.js 22.12+ é necessário (encontrado: $NODE_VERSION)."

case "$ROOT" in
  /mnt/[a-zA-Z]/*)
    warn "Projeto está em $ROOT (filesystem do Windows). Funciona, mas o WSL costuma ser mais rápido em ~/projects/notes-core."
    ;;
esac

# Limpa instâncias anteriores deste projeto, mas nunca mata um processo
# desconhecido só porque ele está usando uma das portas esperadas.
port_in_use() {
  ( : >"/dev/tcp/127.0.0.1/$1" ) >/dev/null 2>&1
}

listener_pids() {
  ss -H -ltnp "sport = :$1" 2>/dev/null |
    grep -oE 'pid=[0-9]+' |
    cut -d= -f2 |
    sort -u || true
}

is_our_listener() {
  local pid="$1"
  local service="$2"
  local args cwd

  [[ -r "/proc/$pid/cmdline" ]] || return 1
  args="$(tr '\0' ' ' <"/proc/$pid/cmdline" 2>/dev/null || true)"
  cwd="$(readlink -f "/proc/$pid/cwd" 2>/dev/null || true)"

  case "$service" in
    backend)
      # O backend é o binário .run/notes-core iniciado com o endereço local.
      [[ "$args" == *"$RUN_DIR/notes-core"* && "$args" == *"$BACKEND_ADDR"* ]]
      ;;
    Vite)
      # O Vite é iniciado a partir do frontend deste mesmo checkout.
      [[ "$cwd" == "$(readlink -f "$FRONTEND_DIR")" &&
         "$args" == *"vite"* &&
         "$args" == *"node_modules"* ]]
      ;;
    *)
      return 1
      ;;
  esac
}

# kill -0 também retorna sucesso para zumbis. Leia o estado real em /proc
# para não esperar nem enviar SIGKILL a um processo que já terminou.
process_state() {
  local pid="$1"
  local stat
  [[ -r "/proc/$pid/stat" ]] || return 1
  stat="$(cat "/proc/$pid/stat" 2>/dev/null)" || return 1
  stat="${stat##*) }"
  printf '%s' "${stat%% *}"
}

process_running() {
  local state
  state="$(process_state "$1" 2>/dev/null || true)"
  [[ -n "$state" && "$state" != "Z" && "$state" != "X" ]]
}

stop_listener() {
  local pid="$1"
  local service="$2"
  local signal="TERM"

  if ! process_running "$pid"; then
    log "$service (PID $pid) já terminou; limpando referência antiga."
    return 0
  fi

  if ! is_our_listener "$pid" "$service"; then
    local details
    details="$(ps -p "$pid" -o comm=,args= 2>/dev/null || true)"
    warn "A porta do $service está ocupada por um processo que não reconheço como parte deste projeto:"
    warn "PID $pid: $details"
    fail "Por segurança, não encerrei esse processo. Libere a porta manualmente e execute ./run.sh novamente."
  fi

  # Vite trata SIGINT como Ctrl+C e consegue remover seu process lock
  # normalmente. O backend Go recebe SIGTERM para fazer graceful shutdown.
  [[ "$service" == "Vite" ]] && signal="INT"
  log "Encerrando instância anterior do $service (PID $pid) com SIG$signal..."
  kill "-$signal" "$pid" 2>/dev/null || true

  for _ in $(seq 1 40); do
    if ! process_running "$pid"; then
      log "$service encerrado."
      return 0
    fi
    sleep 0.25
  done

  warn "$service (PID $pid) não encerrou após SIG$signal; enviando SIGKILL."
  kill -KILL "$pid" 2>/dev/null || true

  for _ in $(seq 1 20); do
    if ! process_running "$pid"; then
      log "$service finalizado."
      return 0
    fi
    sleep 0.25
  done
}

cleanup_port() {
  local port="$1"
  local service="$2"
  local pids pid

  pids="$(listener_pids "$port")"
  if [[ -z "$pids" ]]; then
    if port_in_use "$port"; then
      fail "A porta $port ($service) está ocupada, mas não consegui identificar o PID com ss."
    fi
    return 0
  fi

  while IFS= read -r pid; do
    [[ -n "$pid" ]] || continue
    stop_listener "$pid" "$service"
  done <<< "$pids"

  for _ in $(seq 1 20); do
    if ! port_in_use "$port"; then
      return 0
    fi
    sleep 0.25
  done

  fail "A porta $port ($service) continua ocupada após a limpeza."
}

mkdir -p "$RUN_DIR" "$DATA_DIR" "$(dirname -- "$DB_PATH")"

# Persist a private local password for the dev server and Docker Compose.
# .run/ is ignored by Git and excluded from Docker build contexts.
configure_local_auth() {
  local stored_key="" stored_password="" password_bytes="" newline_count=""

  if [[ -z "${NOTES_AUTH_PASSWORD:-}" && -s "$AUTH_ENV_FILE" ]]; then
    chmod 600 "$AUTH_ENV_FILE"
    IFS='=' read -r stored_key stored_password < "$AUTH_ENV_FILE" || true
    [[ "$stored_key" == "NOTES_AUTH_PASSWORD" ]] || fail "Arquivo $AUTH_ENV_FILE inválido. Esperado: NOTES_AUTH_PASSWORD=<senha>."
    NOTES_AUTH_PASSWORD="$stored_password"
  fi

  if [[ -z "${NOTES_AUTH_PASSWORD:-}" ]]; then
    NOTES_AUTH_PASSWORD="$(od -An -N32 -tx1 /dev/urandom | tr -d '[:space:]')"
    [[ "$NOTES_AUTH_PASSWORD" =~ ^[a-f0-9]{64}$ ]] || fail "Não foi possível gerar a senha local."
    log "Senha inicial gerada e salva em $AUTH_ENV_FILE."
  fi

  newline_count="$(printf '%s' "$NOTES_AUTH_PASSWORD" | wc -l | tr -d ' ')"
  (( newline_count == 0 )) || fail "NOTES_AUTH_PASSWORD não pode conter quebras de linha."
  password_bytes="$(LC_ALL=C printf '%s' "$NOTES_AUTH_PASSWORD" | wc -c | tr -d ' ')"
  (( password_bytes >= 12 && password_bytes <= 1024 )) || fail "NOTES_AUTH_PASSWORD deve conter de 12 a 1.024 bytes."

  (umask 077; printf 'NOTES_AUTH_PASSWORD=%s' "$NOTES_AUTH_PASSWORD" > "$AUTH_ENV_FILE"; echo >> "$AUTH_ENV_FILE")
  chmod 600 "$AUTH_ENV_FILE"
  export NOTES_AUTH_PASSWORD
}

configure_local_auth

cleanup_port 8080 "backend"
cleanup_port 5173 "Vite"

# O Vite 8.4 mantém locks em cacheDir/lock. Um SIGKILL anterior pode deixar
# um JSON antigo; removemos somente locks cujo PID não existe ou é zumbi.
cleanup_stale_vite_locks() {
  local lock_dir="$FRONTEND_DIR/node_modules/.vite/lock"
  [[ -d "$lock_dir" ]] || return 0

  node - "$lock_dir" <<'NODE'
const fs = require("node:fs");
const path = require("node:path");

const lockDir = process.argv[2];
for (const name of fs.readdirSync(lockDir)) {
  if (!name.endsWith(".json")) continue;

  const lockPath = path.join(lockDir, name);
  let record;
  try {
    record = JSON.parse(fs.readFileSync(lockPath, "utf8"));
  } catch {
    // Ignore malformed or concurrently-written files.
    continue;
  }

  const pid = Number(record.pid);
  if (!Number.isInteger(pid) || pid <= 0) continue;

  let stale = false;
  try {
    const stat = fs.readFileSync(`/proc/${pid}/stat`, "utf8");
    const state = stat.slice(stat.lastIndexOf(")") + 2).split(" ")[0];
    stale = state === "Z" || state === "X";
  } catch (error) {
    if (error.code === "ENOENT" || error.code === "ESRCH") {
      stale = true;
    }
  }

  if (stale) {
    try {
      fs.unlinkSync(lockPath);
      console.log(`[notes-core] Lock Vite obsoleto removido (PID ${pid}).`);
    } catch (error) {
      if (error.code !== "ENOENT") throw error;
    }
  }
}
NODE
}

cleanup_stale_vite_locks

log "Conferindo dependências Go..."
(
  cd "$BACKEND_DIR"
  # tidy também cria/atualiza go.sum, evitando o erro 'missing go.sum entry'.
  go mod tidy
)

log "Conferindo dependências JavaScript..."
if [[ ! -d "$FRONTEND_DIR/node_modules" || ! -f "$FRONTEND_DIR/node_modules/.package-lock.json" || ! -f "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package.json" -nt "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package-lock.json" -nt "$FRONTEND_DIR/node_modules/.package-lock.json" ]]; then
  (
    cd "$FRONTEND_DIR"
    npm install --no-audit --no-fund
  )
else
  log "node_modules já está instalado; pulando npm install."
fi

log "Compilando o servidor Go..."
(
  cd "$BACKEND_DIR"
  go build -o "$RUN_DIR/notes-core" ./cmd/server
)

log "Iniciando backend em http://$BACKEND_ADDR ..."
"$RUN_DIR/notes-core" -addr "$BACKEND_ADDR" -db "$DB_PATH" >"$RUN_DIR/backend.log" 2>&1 &
BACKEND_PID=$!

health_url="$BACKEND_URL/api/health"
backend_ready=0
for _ in $(seq 1 40); do
  if curl --silent --show-error --fail "$health_url" >/dev/null 2>&1; then
    backend_ready=1
    break
  fi
  if ! kill -0 "$BACKEND_PID" 2>/dev/null; then
    warn "O backend encerrou durante a inicialização. Log: $RUN_DIR/backend.log"
    cat "$RUN_DIR/backend.log" >&2 || true
    exit 1
  fi
  sleep 0.25
done
if [[ "$backend_ready" -ne 1 ]]; then
  warn "O backend não respondeu ao health check. Log: $RUN_DIR/backend.log"
  cat "$RUN_DIR/backend.log" >&2 || true
  exit 1
fi

log "Backend pronto. Iniciando Vite..."
(
  cd "$FRONTEND_DIR"
  # Executa o binário diretamente para que FRONTEND_PID seja o próprio Vite,
  # e não um processo npm intermediário que pode mascarar uma falha.
  # Mantém a detecção nativa de instâncias duplicadas do Vite.
  exec ./node_modules/.bin/vite --host 127.0.0.1 --strictPort
) &
FRONTEND_PID=$!

frontend_ready=0
for _ in $(seq 1 60); do
  if curl --silent --show-error --fail "$FRONTEND_URL" >/dev/null 2>&1; then
    frontend_ready=1
    break
  fi
  if ! kill -0 "$FRONTEND_PID" 2>/dev/null; then
    warn "O Vite encerrou durante a inicialização."
    exit 1
  fi
  sleep 0.25
done
if [[ "$frontend_ready" -ne 1 ]]; then
  warn "O frontend não respondeu em $FRONTEND_URL. Verifique se a porta 5173 está livre."
  exit 1
fi

log "Projeto iniciado."
log "Senha salva em .run/auth.env (permissão 600). Consulte com: cat .run/auth.env"
printf '\n  Frontend: %s\n  API:      %s\n  Banco:    %s\n\n' "$FRONTEND_URL" "$BACKEND_URL" "$DB_PATH"
log "Pressione Ctrl+C para encerrar frontend e backend."

if [[ "${NO_BROWSER:-0}" != "1" ]]; then
  if command -v wslview >/dev/null 2>&1; then
    wslview "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif grep -qi microsoft /proc/version 2>/dev/null && command -v cmd.exe >/dev/null 2>&1; then
    cmd.exe /c start "" "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$FRONTEND_URL" >/dev/null 2>&1 &
  fi
fi

wait "$FRONTEND_PID"
\n'* && "$NOTES_AUTH_PASSWORD" != *
cleanup_port 8080 "backend"
cleanup_port 5173 "Vite"

# O Vite 8.4 mantém locks em cacheDir/lock. Um SIGKILL anterior pode deixar
# um JSON antigo; removemos somente locks cujo PID não existe ou é zumbi.
cleanup_stale_vite_locks() {
  local lock_dir="$FRONTEND_DIR/node_modules/.vite/lock"
  [[ -d "$lock_dir" ]] || return 0

  node - "$lock_dir" <<'NODE'
const fs = require("node:fs");
const path = require("node:path");

const lockDir = process.argv[2];
for (const name of fs.readdirSync(lockDir)) {
  if (!name.endsWith(".json")) continue;

  const lockPath = path.join(lockDir, name);
  let record;
  try {
    record = JSON.parse(fs.readFileSync(lockPath, "utf8"));
  } catch {
    // Ignore malformed or concurrently-written files.
    continue;
  }

  const pid = Number(record.pid);
  if (!Number.isInteger(pid) || pid <= 0) continue;

  let stale = false;
  try {
    const stat = fs.readFileSync(`/proc/${pid}/stat`, "utf8");
    const state = stat.slice(stat.lastIndexOf(")") + 2).split(" ")[0];
    stale = state === "Z" || state === "X";
  } catch (error) {
    if (error.code === "ENOENT" || error.code === "ESRCH") {
      stale = true;
    }
  }

  if (stale) {
    try {
      fs.unlinkSync(lockPath);
      console.log(`[notes-core] Lock Vite obsoleto removido (PID ${pid}).`);
    } catch (error) {
      if (error.code !== "ENOENT") throw error;
    }
  }
}
NODE
}

cleanup_stale_vite_locks

log "Conferindo dependências Go..."
(
  cd "$BACKEND_DIR"
  # tidy também cria/atualiza go.sum, evitando o erro 'missing go.sum entry'.
  go mod tidy
)

log "Conferindo dependências JavaScript..."
if [[ ! -d "$FRONTEND_DIR/node_modules" || ! -f "$FRONTEND_DIR/node_modules/.package-lock.json" || ! -f "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package.json" -nt "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package-lock.json" -nt "$FRONTEND_DIR/node_modules/.package-lock.json" ]]; then
  (
    cd "$FRONTEND_DIR"
    npm install --no-audit --no-fund
  )
else
  log "node_modules já está instalado; pulando npm install."
fi

log "Compilando o servidor Go..."
(
  cd "$BACKEND_DIR"
  go build -o "$RUN_DIR/notes-core" ./cmd/server
)

log "Iniciando backend em http://$BACKEND_ADDR ..."
"$RUN_DIR/notes-core" -addr "$BACKEND_ADDR" -db "$DB_PATH" >"$RUN_DIR/backend.log" 2>&1 &
BACKEND_PID=$!

health_url="$BACKEND_URL/api/health"
backend_ready=0
for _ in $(seq 1 40); do
  if curl --silent --show-error --fail "$health_url" >/dev/null 2>&1; then
    backend_ready=1
    break
  fi
  if ! kill -0 "$BACKEND_PID" 2>/dev/null; then
    warn "O backend encerrou durante a inicialização. Log: $RUN_DIR/backend.log"
    cat "$RUN_DIR/backend.log" >&2 || true
    exit 1
  fi
  sleep 0.25
done
if [[ "$backend_ready" -ne 1 ]]; then
  warn "O backend não respondeu ao health check. Log: $RUN_DIR/backend.log"
  cat "$RUN_DIR/backend.log" >&2 || true
  exit 1
fi

log "Backend pronto. Iniciando Vite..."
(
  cd "$FRONTEND_DIR"
  # Executa o binário diretamente para que FRONTEND_PID seja o próprio Vite,
  # e não um processo npm intermediário que pode mascarar uma falha.
  # Mantém a detecção nativa de instâncias duplicadas do Vite.
  exec ./node_modules/.bin/vite --host 127.0.0.1 --strictPort
) &
FRONTEND_PID=$!

frontend_ready=0
for _ in $(seq 1 60); do
  if curl --silent --show-error --fail "$FRONTEND_URL" >/dev/null 2>&1; then
    frontend_ready=1
    break
  fi
  if ! kill -0 "$FRONTEND_PID" 2>/dev/null; then
    warn "O Vite encerrou durante a inicialização."
    exit 1
  fi
  sleep 0.25
done
if [[ "$frontend_ready" -ne 1 ]]; then
  warn "O frontend não respondeu em $FRONTEND_URL. Verifique se a porta 5173 está livre."
  exit 1
fi

log "Projeto iniciado."
printf '\n  Frontend: %s\n  API:      %s\n  Banco:    %s\n\n' "$FRONTEND_URL" "$BACKEND_URL" "$DB_PATH"
log "Pressione Ctrl+C para encerrar frontend e backend."

if [[ "${NO_BROWSER:-0}" != "1" ]]; then
  if command -v wslview >/dev/null 2>&1; then
    wslview "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif grep -qi microsoft /proc/version 2>/dev/null && command -v cmd.exe >/dev/null 2>&1; then
    cmd.exe /c start "" "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$FRONTEND_URL" >/dev/null 2>&1 &
  fi
fi

wait "$FRONTEND_PID"
\r'* ]] || fail "NOTES_AUTH_PASSWORD não pode conter quebras de linha."
  password_bytes="$(LC_ALL=C printf '%s' "$NOTES_AUTH_PASSWORD" | wc -c | tr -d ' ')"
  (( password_bytes >= 12 && password_bytes <= 1024 )) || fail "NOTES_AUTH_PASSWORD deve conter de 12 a 1.024 bytes."

  (umask 077; printf 'NOTES_AUTH_PASSWORD=%s\n' "$NOTES_AUTH_PASSWORD" > "$AUTH_ENV_FILE")
  chmod 600 "$AUTH_ENV_FILE"
  export NOTES_AUTH_PASSWORD
}

configure_local_auth

cleanup_port 8080 "backend"
cleanup_port 5173 "Vite"

# O Vite 8.4 mantém locks em cacheDir/lock. Um SIGKILL anterior pode deixar
# um JSON antigo; removemos somente locks cujo PID não existe ou é zumbi.
cleanup_stale_vite_locks() {
  local lock_dir="$FRONTEND_DIR/node_modules/.vite/lock"
  [[ -d "$lock_dir" ]] || return 0

  node - "$lock_dir" <<'NODE'
const fs = require("node:fs");
const path = require("node:path");

const lockDir = process.argv[2];
for (const name of fs.readdirSync(lockDir)) {
  if (!name.endsWith(".json")) continue;

  const lockPath = path.join(lockDir, name);
  let record;
  try {
    record = JSON.parse(fs.readFileSync(lockPath, "utf8"));
  } catch {
    // Ignore malformed or concurrently-written files.
    continue;
  }

  const pid = Number(record.pid);
  if (!Number.isInteger(pid) || pid <= 0) continue;

  let stale = false;
  try {
    const stat = fs.readFileSync(`/proc/${pid}/stat`, "utf8");
    const state = stat.slice(stat.lastIndexOf(")") + 2).split(" ")[0];
    stale = state === "Z" || state === "X";
  } catch (error) {
    if (error.code === "ENOENT" || error.code === "ESRCH") {
      stale = true;
    }
  }

  if (stale) {
    try {
      fs.unlinkSync(lockPath);
      console.log(`[notes-core] Lock Vite obsoleto removido (PID ${pid}).`);
    } catch (error) {
      if (error.code !== "ENOENT") throw error;
    }
  }
}
NODE
}

cleanup_stale_vite_locks

log "Conferindo dependências Go..."
(
  cd "$BACKEND_DIR"
  # tidy também cria/atualiza go.sum, evitando o erro 'missing go.sum entry'.
  go mod tidy
)

log "Conferindo dependências JavaScript..."
if [[ ! -d "$FRONTEND_DIR/node_modules" || ! -f "$FRONTEND_DIR/node_modules/.package-lock.json" || ! -f "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package.json" -nt "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package-lock.json" -nt "$FRONTEND_DIR/node_modules/.package-lock.json" ]]; then
  (
    cd "$FRONTEND_DIR"
    npm install --no-audit --no-fund
  )
else
  log "node_modules já está instalado; pulando npm install."
fi

log "Compilando o servidor Go..."
(
  cd "$BACKEND_DIR"
  go build -o "$RUN_DIR/notes-core" ./cmd/server
)

log "Iniciando backend em http://$BACKEND_ADDR ..."
"$RUN_DIR/notes-core" -addr "$BACKEND_ADDR" -db "$DB_PATH" >"$RUN_DIR/backend.log" 2>&1 &
BACKEND_PID=$!

health_url="$BACKEND_URL/api/health"
backend_ready=0
for _ in $(seq 1 40); do
  if curl --silent --show-error --fail "$health_url" >/dev/null 2>&1; then
    backend_ready=1
    break
  fi
  if ! kill -0 "$BACKEND_PID" 2>/dev/null; then
    warn "O backend encerrou durante a inicialização. Log: $RUN_DIR/backend.log"
    cat "$RUN_DIR/backend.log" >&2 || true
    exit 1
  fi
  sleep 0.25
done
if [[ "$backend_ready" -ne 1 ]]; then
  warn "O backend não respondeu ao health check. Log: $RUN_DIR/backend.log"
  cat "$RUN_DIR/backend.log" >&2 || true
  exit 1
fi

log "Backend pronto. Iniciando Vite..."
(
  cd "$FRONTEND_DIR"
  # Executa o binário diretamente para que FRONTEND_PID seja o próprio Vite,
  # e não um processo npm intermediário que pode mascarar uma falha.
  # Mantém a detecção nativa de instâncias duplicadas do Vite.
  exec ./node_modules/.bin/vite --host 127.0.0.1 --strictPort
) &
FRONTEND_PID=$!

frontend_ready=0
for _ in $(seq 1 60); do
  if curl --silent --show-error --fail "$FRONTEND_URL" >/dev/null 2>&1; then
    frontend_ready=1
    break
  fi
  if ! kill -0 "$FRONTEND_PID" 2>/dev/null; then
    warn "O Vite encerrou durante a inicialização."
    exit 1
  fi
  sleep 0.25
done
if [[ "$frontend_ready" -ne 1 ]]; then
  warn "O frontend não respondeu em $FRONTEND_URL. Verifique se a porta 5173 está livre."
  exit 1
fi

log "Projeto iniciado."
printf '\n  Frontend: %s\n  API:      %s\n  Banco:    %s\n\n' "$FRONTEND_URL" "$BACKEND_URL" "$DB_PATH"
log "Pressione Ctrl+C para encerrar frontend e backend."

if [[ "${NO_BROWSER:-0}" != "1" ]]; then
  if command -v wslview >/dev/null 2>&1; then
    wslview "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif grep -qi microsoft /proc/version 2>/dev/null && command -v cmd.exe >/dev/null 2>&1; then
    cmd.exe /c start "" "$FRONTEND_URL" >/dev/null 2>&1 || true
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$FRONTEND_URL" >/dev/null 2>&1 &
  fi
fi

wait "$FRONTEND_PID"
