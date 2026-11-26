-- .ws/ws.lua — Interactive Bootstrap & Service Definitions for the ws 'server' template.
-- Run `ws bootstrap` anytime to reconfigure enabled server features and LLM models.

local state = ws.state.get()

local function has_service(list, id)
  for _, v in ipairs(list or {}) do
    if v == id then return true end
  end
  return false
end

ws.bootstrap(function()
  print(ws.ui.style({ bold = true, fg = "#7D56F4" }, "ws Server Container Bootstrap"))

  local selected = ws.ui.multiselect({
    title = "Select server features to enable inside this container:",
    description = "Space to toggle, Enter to confirm",
    options = {
      { label = "Borg Backup SSH Vault (sshd + borg serve)", value = "borg" },
      { label = "Local LLM Server (Ollama with GPU passthrough)", value = "ollama" },
      { label = "Distributed Rust/C++ Compilation Cache (sccache)", value = "sccache" },
      { label = "Forgejo Git Server + Actions Runner", value = "forgejo" },
      { label = "Local LAN OCI Container Registry", value = "registry" },
      { label = "Project Website & Documentation Server", value = "sites" },
      { label = "ws Web UI Dashboard", value = "web" },
    },
    defaults = state.services or { "borg", "ollama", "sccache", "forgejo", "registry", "sites", "web" },
  })
  state.services = selected

  if has_service(selected, "borg") then
    state.borg_port = ws.ui.input({
      title = "SSH port for the containerized Borg server:",
      default = state.borg_port or "2284",
    })
    state.borg_dir = ws.ui.input({
      title = "Container directory for Borg backup repositories:",
      default = state.borg_dir or "/srv/backups/borg",
    })
  end

  if has_service(selected, "ollama") then
    state.ollama_models = ws.ui.multiselect({
      title = "Select Ollama LLM models to pre-pull into persistent volume:",
      description = "Models are stored in the container's persistent home volume",
      options = {
        { label = "Qwen 2.5 Coder 14B (Dense coding & refactoring)", value = "qwen2.5-coder:14b" },
        { label = "Qwen 3 30B-A3B (Fast MoE coding & reasoning for 32GB RAM)", value = "qwen3:30b-a3b" },
        { label = "Qwen 2.5 Coder 32B (Large dense coding)", value = "qwen2.5-coder:32b" },
        { label = "Nomic Embed Text (Fast codebase embeddings / RAG)", value = "nomic-embed-text" },
        { label = "DeepSeek R1 14B (Reasoning)", value = "deepseek-r1:14b" },
      },
      defaults = state.ollama_models or { "qwen2.5-coder:14b", "nomic-embed-text" },
    })
  end

  if has_service(selected, "sccache") then
    state.sccache_port = ws.ui.input({
      title = "Port for sccache distributed compilation daemon:",
      default = state.sccache_port or "4284",
    })
  end

  if has_service(selected, "forgejo") then
    state.forgejo_port = ws.ui.input({
      title = "Web port for Forgejo Git server:",
      default = state.forgejo_port or "3084",
    })
    state.forgejo_backup = ws.ui.confirm({
      title = "Enable automated daily background backups of Forgejo to .ws/backups/?",
      default = state.forgejo_backup ~= false,
    })
  end

  if has_service(selected, "registry") then
    state.registry_port = ws.ui.input({
      title = "Port for LAN OCI container registry:",
      default = state.registry_port or "5084",
    })
  end

  if has_service(selected, "sites") then
    state.sites_port = ws.ui.input({
      title = "Port for Project Website server:",
      default = state.sites_port or "8084",
    })
  end

  if has_service(selected, "web") then
    state.web_port = ws.ui.input({
      title = "Port for ws Web UI Dashboard:",
      default = state.web_port or "8484",
    })
  end

  ws.state.set(state)
  ws.log("Saved server configuration to .ws/state.json")

  if ws.ui.confirm({ title = "Provision container and pull selected models now?", default = false }) then
    local cstatus = ws.container.status()
    if not cstatus.running then
      ws.log("Container is not running; run 'ws run' first, then 'ws bootstrap' to provision.")
    else
      ws.container.exec({ "sh", "-c", "sh /workspace/.ws/install-tools.sh" })
      if has_service(selected, "borg") then
        ws.container.exec({ "sh", "-c", "sudo ssh-keygen -A && sudo mkdir -p " .. (state.borg_dir or "/srv/backups/borg") })
      end
      if has_service(selected, "ollama") and state.ollama_models then
        for _, model in ipairs(state.ollama_models) do
          ws.log("Pulling Ollama model: " .. model)
          ws.container.exec({ "sh", "-c", "ollama serve >/tmp/ollama-init.log 2>&1 & sleep 2; ollama pull " .. model })
        end
      end
    end
  end
end)

local active = state.services or { "borg", "ollama", "sccache", "forgejo", "registry", "sites", "web" }

if has_service(active, "borg") then
  ws.service("borg-sshd", {
    description = "SSH server for Borg backup repositories",
    command = { "sh", "-c", "sudo ssh-keygen -A && sudo mkdir -p /run/sshd && sudo mkdir -p " .. (state.borg_dir or "/srv/backups/borg") .. " && sudo chown -R ${USER:-$(id -un)} " .. (state.borg_dir or "/srv/backups/borg") .. " && sudo usermod -p '*' ${USER:-$(id -un)} 2>/dev/null || true; mkdir -p $HOME/.ssh && chmod 700 $HOME/.ssh && if [ -f /workspace/.ws/authorized_keys ]; then cp /workspace/.ws/authorized_keys $HOME/.ssh/authorized_keys && chmod 600 $HOME/.ssh/authorized_keys; fi && exec sudo /usr/sbin/sshd -D -e -o ListenAddress={{bind_addr}} -p " .. (state.borg_port or "2284") },
  })
end

if has_service(active, "ollama") then
  ws.service("ollama", {
    description = "Ollama local LLM server",
    command = { "ollama", "serve" },
    env = { OLLAMA_HOST = "{{bind_addr}}:{{port}}" },
  })
end

if has_service(active, "sccache") then
  ws.service("sccache", {
    description = "sccache distributed Rust/C++ build cache",
    -- socat fronts loopback-only sccache on {{bind_addr}}:{{port}} so a
    -- published port (macOS/VM engines) can reach it; see modules/sccache.
    command = { "sh", "-c", "inner=$(( {{port}} + 20000 )); SCCACHE_SERVER_PORT=$inner sccache >/tmp/ws-sccache.log 2>&1 & sp=$!; socat TCP-LISTEN:{{port}},bind={{bind_addr}},fork,reuseaddr TCP4:localhost:$inner >/dev/null 2>&1 & sap=$!; cleanup() { kill $sp $sap 2>/dev/null; }; trap cleanup EXIT; trap 'cleanup; exit 0' TERM INT; sleep 1; kill -0 $sp || { echo 'sccache failed to start' >&2; exit 1; }; wait $sap" },
    env = {
      SCCACHE_SERVER_PORT = state.sccache_port or "{{port}}",
      SCCACHE_IDLE_TIMEOUT = "0",
      SCCACHE_START_SERVER = "1",
      SCCACHE_NO_DAEMON = "1",
    },
  })
end

if has_service(active, "forgejo") then
  ws.service("forgejo", {
    description = "Forgejo Git server",
    command = { "sh", "-c", "sh /workspace/.ws/forgejo-setup.sh {{bind_addr}} {{port}} && exec forgejo web --work-path $HOME/.forgejo --config $HOME/.forgejo/custom/conf/app.ini --port {{port}}" },
  })
  ws.service("forgejo-runner", {
    description = "Forgejo Actions CI runner daemon",
    command = { "sh", "-c", "cd $HOME && while true; do until curl -s http://{{bind_addr}}:" .. (state.forgejo_port or "3084") .. "/api/v1/version >/dev/null 2>&1; do sleep 1; done; if [ ! -f .runner ]; then TOKEN=$(forgejo actions generate-runner-token --work-path $HOME/.forgejo --config $HOME/.forgejo/custom/conf/app.ini 2>/dev/null | tr -d '\\r\\n'); if [ -n \"$TOKEN\" ]; then forgejo-runner register --no-interactive --instance http://{{bind_addr}}:" .. (state.forgejo_port or "3084") .. " --token \"$TOKEN\" --name \"ws-runner\" --labels \"self-hosted:host,arch:host,linux:host\" || true; fi; fi; if [ -f .runner ]; then forgejo-runner daemon || rm -f .runner; fi; sleep 2; done" },
  })
  if has_service(active, "forgejo-backup") or state.forgejo_backup then
    ws.service("forgejo-backup", {
      description = "Automated daily Forgejo backup daemon (dumps into .ws/backups/)",
      command = { "sh", "-c", "while true; do sleep 86400; mkdir -p /workspace/.ws/backups; sudo -u ${USER:-$(id -un)} forgejo dump --work-path $HOME/.forgejo --config $HOME/.forgejo/custom/conf/app.ini --file /workspace/.ws/backups/forgejo-dump-$(date +%Y%m%d-%H%M%S).tar.gz --type tar.gz 2>/dev/null; find /workspace/.ws/backups -name 'forgejo-dump-*.tar.gz' -mtime +14 -delete 2>/dev/null || true; done" },
    })
  end
end

if has_service(active, "registry") then
  ws.service("registry", {
    description = "LAN OCI container registry",
    command = { "sh", "-c", "if command -v registry >/dev/null 2>&1 && [ -f /etc/docker/registry/config.yml ]; then exec registry serve /etc/docker/registry/config.yml; else exec socat TCP-LISTEN:{{port}},bind={{bind_addr}},fork,reuseaddr TCP:{{bind_addr}}:" .. (state.forgejo_port or "3084") .. "; fi" },
  })
end

if has_service(active, "sites") then
  ws.service("sites", {
    description = "Project website & documentation server",
    command = { "sh", "-c", "DIR=/workspace; if [ -d /workspace/.ws/site ]; then DIR=/workspace/.ws/site; fi; exec python3 -m http.server {{port}} --bind {{bind_addr}} --directory \"$DIR\"" },
  })
end

if has_service(active, "web") then
  ws.service("web", {
    description = "ws Web UI Dashboard",
    command = { "ws", "web", "--port", state.web_port or "8484", "--exposure", "{{exposure}}" },
  })
end

-- ── Backup & Disaster Recovery Tasks ──

ws.task("backup-forgejo", {
  description = "Create atomic dump of Forgejo repos, database, and config into .ws/backups",
  run = function()
    local ts = os.date("%Y%m%d-%H%M%S")
    local backup_file = "/workspace/.ws/backups/forgejo-dump-" .. ts .. ".tar.gz"
    ws.log("Creating atomic Forgejo backup: " .. backup_file .. "...")
    local res = ws.container.exec({
      "sh", "-c",
      "mkdir -p /workspace/.ws/backups && sudo -u ${USER:-$(id -un)} forgejo dump --work-path $HOME/.forgejo --config $HOME/.forgejo/custom/conf/app.ini --tempdir /tmp --file " .. backup_file .. " --type tar.gz"
    })
    if res.code == 0 then
      ws.log("Forgejo backup completed successfully: " .. backup_file)
    else
      error("Forgejo backup failed (exit " .. tostring(res.code) .. "): " .. (res.stderr or res.stdout or ""))
    end
  end,
})

ws.task("restore-forgejo", {
  description = "Restore Forgejo from a dump archive: ws task restore-forgejo <archive.tar.gz>",
  run = function(ctx)
    local archive = ctx.args and ctx.args[1]
    if not archive or archive == "" then
      error("Usage: ws task restore-forgejo <archive.tar.gz>")
    end
    ws.log("Restoring Forgejo from " .. archive .. "...")
    local cmd = "ARCHIVE=\"" .. archive .. "\"; if [ ! -f \"$ARCHIVE\" ] && [ -f \"/workspace/$ARCHIVE\" ]; then ARCHIVE=\"/workspace/$ARCHIVE\"; fi; if [ ! -f \"$ARCHIVE\" ] && [ -f \"/workspace/.ws/backups/$ARCHIVE\" ]; then ARCHIVE=\"/workspace/.ws/backups/$ARCHIVE\"; fi; if [ ! -f \"$ARCHIVE\" ]; then echo \"Archive not found: $ARCHIVE\" >&2; exit 1; fi; TMP=$(mktemp -d); tar -C \"$TMP\" -xzf \"$ARCHIVE\" && cp -rf \"$TMP/custom\" $HOME/.forgejo/ && cp -rf \"$TMP/data\" $HOME/.forgejo/ && chown -R ${USER:-$(id -un)} $HOME/.forgejo && rm -rf \"$TMP\""
    local res = ws.container.exec({ "sh", "-c", cmd })
    if res.code == 0 then
      ws.log("Forgejo restore complete. Restart service with: ws module start forgejo")
    else
      error("Forgejo restore failed: " .. (res.stderr or res.stdout or ""))
    end
  end,
})

ws.task("rotate-backups", {
  description = "Prune backups in .ws/backups older than 14 days",
  run = function()
    local res = ws.host.exec({ "sh", "-c", "if [ -d .ws/backups ]; then find .ws/backups -name 'forgejo-dump-*.tar.gz' -mtime +14 -delete; fi" })
    if res.code == 0 then
      ws.log("Rotated backups: deleted archives older than 14 days")
    else
      error("Rotate backups failed: " .. (res.stderr or res.stdout or ""))
    end
  end,
})
