# whatsapp-mcp

WhatsApp MCP server. Send and read WhatsApp messages from any AI assistant that supports [MCP](https://modelcontextprotocol.io/) — Claude desktop, Claude Code, OpenClaw, and more.

> Fork of [toloco/whasapo](https://github.com/toloco/whasapo). Not affiliated with [lharries/whatsapp-mcp](https://github.com/lharries/whatsapp-mcp) (a separate Python project). Upgrading from whasapo? Your session in `~/.whasapo` is copied to `~/.wamcp` automatically on first start, no re-pairing needed.

## Install

**macOS / Linux:**

```bash
curl -sSL https://raw.githubusercontent.com/tsc-org/whatsapp-mcp/main/install.sh | bash
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/tsc-org/whatsapp-mcp/main/install.ps1 | iex
```

This will:
1. Download the latest binary for your platform
2. Configure the Claude desktop app
3. Walk you through linking your WhatsApp account (QR code scan)

After install, **restart your AI app**.

## Setup by app

### Claude Desktop

The installer configures this automatically. If you need to do it manually, add to `~/Library/Application Support/Claude/claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "whatsapp": {
      "command": "~/.wamcp/wamcp",
      "args": ["serve"]
    }
  }
}
```

Restart Claude Desktop. The WhatsApp tools will be available immediately.

### Claude Code

Add the MCP server to your project or global settings:

```bash
claude mcp add whatsapp ~/.wamcp/wamcp serve
```

Or add to `~/.claude/settings.json`:

```json
{
  "mcpServers": {
    "whatsapp": {
      "command": "~/.wamcp/wamcp",
      "args": ["serve"]
    }
  }
}
```

### OpenClaw

In OpenClaw settings, add a new MCP server:

- **Name:** whatsapp
- **Command:** `~/.wamcp/wamcp`
- **Arguments:** `serve`

Or add to your OpenClaw config file:

```json
{
  "mcpServers": {
    "whatsapp": {
      "command": "~/.wamcp/wamcp",
      "args": ["serve"]
    }
  }
}
```

### Any MCP-compatible client

whatsapp-mcp is a standard MCP server using stdio transport. Point any MCP client at:

```
command: ~/.wamcp/wamcp
args: serve
```

## What can you do with it?

Ask your AI assistant things like:

- "Show me my recent WhatsApp messages"
- "Send a WhatsApp message to John saying I'll be 10 minutes late"
- "What messages did I get in the family group?"
- "Find my contact named Sarah"
- "Reply to Mom's last message saying thanks"
- "Summarize what I missed in the work group chat"

## Available tools

| Tool | Description |
|------|-------------|
| `send_message` | Send a text message to a contact or group |
| `list_chats` | List recent chats with last message preview |
| `get_messages` | Get messages, optionally filtered by chat |
| `search_contacts` | Search contacts by name or phone number |

## Commands

```
wamcp pair        Link your WhatsApp account (QR code)
wamcp serve       Start the MCP server (your AI app does this automatically)
wamcp status      Check if everything is working
wamcp update      Update to the latest version
wamcp uninstall   Remove wamcp completely
wamcp version     Print version
```

## Troubleshooting

**"Claude doesn't show WhatsApp tools"**
Restart the app after installing.

**"Can't be opened because Apple cannot check it for malicious software"**
Run this, then try again:
```bash
xattr -d com.apple.quarantine ~/.wamcp/wamcp
```

**"Connection failed" or "not paired"**
Your WhatsApp link may have expired. Re-pair:
```bash
wamcp pair
```

**"No messages found"**
Messages from before the first install won't appear. Once installed, messages are stored persistently and survive restarts.

## Uninstall

```bash
wamcp uninstall
```

Or remotely:
```bash
curl -sSL https://raw.githubusercontent.com/tsc-org/whatsapp-mcp/main/install.sh | bash -s -- --uninstall
```

## Build from source

Requires Go 1.23+.

```bash
make build          # build for your machine → bin/wamcp
make release        # macOS universal binary → dist/wamcp-VERSION-macos.zip
make release-all    # all platforms → dist/wamcp-VERSION-{macos,linux,windows}.*
```

## How it works

whatsapp-mcp is an [MCP server](https://modelcontextprotocol.io/) that connects to WhatsApp using the [whatsmeow](https://github.com/tulir/whatsmeow) library — the same protocol the official WhatsApp apps use.

Your WhatsApp session is stored locally in `~/.wamcp/session.db`. Messages are persisted in SQLite so they survive restarts. No data is sent to any third-party server.
