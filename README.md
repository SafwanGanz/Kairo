# Kairo

Kairo is a Go Discord management bot backed by Supabase PostgreSQL. The repository includes its configuration, database, gateway, and slash-command foundation, plus an initial resumable `/setup` wizard for server structure. Moderation and other management modules are not yet implemented.

## Quick start

1. Create a Discord application and bot, then copy its bot token.
2. Create a Supabase project and obtain its PostgreSQL connection string. Keep credentials private and use SSL.
3. Copy `.env.example` to `.env` and set `DISCORD_TOKEN` and `DATABASE_URL`.
4. Invite the bot with `bot` and `applications.commands` scopes. To deploy setup resources, grant it `Manage Channels` and `Manage Roles` (or `Administrator`), plus `Send Messages` in the welcome channel. The bot requests only the `GUILDS` gateway intent.
5. Run `go run ./cmd/kairo`, or `docker compose up --build`.

The process checks database connectivity, applies embedded migrations, then opens the Discord gateway. Slash commands are registered globally when Discord reports the gateway ready, so they can take time to propagate.

## Configuration

See `.env.example`. `DATABASE_MAX_CONNS` and `DATABASE_MIN_CONNS` configure pgx pooling. `LOG_LEVEL` accepts `debug`, `info`, `warn`, or `error`. The current functionality does not require message content or member privileged intents.

## Current scope

`/ping` and `/about` validate the command path. `/setup` opens a resumable, administrator-only ephemeral wizard for community identity, starter channel categories, starter roles, and module preferences. Deployment creates missing roles, categories, and channels, reuses exact name matches, and records operations/results in PostgreSQL so partial deployments can be retried.

Setup makes Rules, Announcements, Welcome, Get Roles, and Server Updates visible and readable to all members, preserving unrelated permission overwrites. When the Welcome option is enabled, it posts the configured message in the public welcome channel and updates that same message on later deployments. It does not automate a new message for each member joining. Setup also does not configure other channel overwrites, assign roles to members, activate moderation/security/logging services, or configure the other community features. Module selections are saved as preferences and are not an indication that those services are running. Guild records use Discord snowflakes as text keys so each server's settings remain isolated.

The source is organized as a modular monolith: Discord gateway code lives under `internal/bot`, setup state and configuration under `internal/modules/setup`, configuration under `internal/config`, and PostgreSQL connectivity and migrations under `internal/database`.
