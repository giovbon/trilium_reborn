#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$ROOT/backend"
FRONTEND_DIR="$ROOT/frontend"
RUN_DIR="$ROOT/.run"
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

GO_VERSION="$(go env GOVERSION | sed 's/^go//')"
NODE_VERSION="$(node --version | sed 's/^v//')"
version_ge "$GO_VERSION" "1.23.0" || fail "Go 1.23+ é necessário (encontrado: $GO_VERSION)."
version_ge "$NODE_VERSION" "22.12.0" || fail "Node.js 22.12+ é necessário (encontrado: $NODE_VERSION)."

case "$ROOT" in
  /mnt/[a-zA-Z]/*)
    warn "Projeto está em $ROOT (filesystem do Windows). Funciona, mas o WSL costuma ser mais rápido em ~/projects/notes-core."
    ;;
esac

# Não confie apenas no health check: uma instância antiga poderia responder
# na mesma porta e fazer o script acreditar que o processo recém-iniciado funcionou.
port_in_use() {
  ( : >"/dev/tcp/127.0.0.1/$1" ) >/dev/null 2>&1
}

assert_port_free() {
  local port="$1"
  local service="$2"
  if port_in_use "$port"; then
    warn "A porta $port ($service) já está em uso."
    if command -v ss >/dev/null 2>&1; then
      ss -ltnp "sport = :$port" 2>/dev/null | tail -n +2 >&2 || true
    fi
    fail "Encerre o processo que está usando a porta $port e execute ./run.sh novamente."
  fi
}

assert_port_free 8080 "backend"
assert_port_free 5173 "Vite"

mkdir -p "$RUN_DIR" "$DATA_DIR" "$(dirname -- "$DB_PATH")"

log "Conferindo dependências Go..."
(
  cd "$BACKEND_DIR"
  # tidy também cria/atualiza go.sum, evitando o erro 'missing go.sum entry'.
  go mod tidy
)

log "Conferindo dependências JavaScript..."
if [[ ! -d "$FRONTEND_DIR/node_modules" || ! -f "$FRONTEND_DIR/package-lock.json" || "$FRONTEND_DIR/package.json" -nt "$FRONTEND_DIR/package-lock.json" ]]; then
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
