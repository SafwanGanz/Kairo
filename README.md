# Kairo

Kairo is a Go Discord community bot backed by Supabase PostgreSQL, with a resumable `/setup` wizard, community tools, moderation, safety monitoring, and audit logging.

## Quick start

1. Create a Discord application and bot, then copy its bot token.
2. Create a Supabase project and obtain its PostgreSQL connection string. Keep credentials private and use SSL.
3. Copy `.env.example` to `.env` and set `DISCORD_TOKEN` and `DATABASE_URL`.
4. Invite the bot with `bot` and `applications.commands` scopes. Grant only the permissions needed by the features you enable: setup needs `Manage Channels` and `Manage Roles`; role menus need `Manage Roles` and a sufficiently high bot role; AutoMod needs `Manage Messages` and `Moderate Members`; moderation actions need their corresponding permissions; polls, suggestions, welcome posts, and audit embeds need `Send Messages` and `Embed Links` in their channels.
5. In the Discord Developer Portal, enable the privileged **Server Members Intent** and **Message Content Intent** for the bot. Kairo uses these for join welcomes, security monitoring, and AutoMod.
6. Run `go run ./cmd/kairo`, or `docker compose up --build`.

The process checks database connectivity, applies embedded migrations, then opens the Discord gateway. Slash commands are registered globally when Discord reports the gateway ready, so they can take time to propagate.

## Configuration

See `.env.example`. `DATABASE_MAX_CONNS` and `DATABASE_MIN_CONNS` configure pgx pooling. `LOG_LEVEL` accepts `debug`, `info`, `warn`, or `error`.

## Current scope

`/setup` is a resumable, administrator-only wizard. Deployment creates missing roles and channels, reuses exact name matches, sets the information channels readable by all members, posts/updates the configured public welcome message, and activates selected modules. Setup operations are recorded in PostgreSQL so partial deployments can be retried.

Available community features:

- `/selfrole add`, `/selfrole remove`, and `/selfrole panel` manage a persistent self-role menu. Roles with elevated permissions or above Kairo's role are rejected.
- `/poll` creates a public poll with up to five choices; `/poll-close` closes it. Votes are persisted and members may change their vote while it is open.
- `/suggest` posts a suggestion with up/down voting; moderators use `/suggestion-status` to accept or decline it.
- `/warn`, `/timeout`, `/kick`, and `/ban` are permission-gated moderation commands. Cases and reasons are recorded; Discord role hierarchy remains authoritative.
- Enabled Welcome sends the configured message to new members in the public welcome channel. Enabled AutoMod removes mass-mention messages and short message floods; mass mentions receive a one-minute timeout. It does not auto-ban anyone.
- Enabled Security alerts staff about bot joins, very new accounts, and join spikes (10 joins in 30 seconds). These are review alerts, not automatic bans.
- Enabled Logging sends member, channel, role, ban, and message-deletion events to the staff logs channel. Moderation, AutoMod, and security actions also send their own audit notices. Deleted message contents are not stored.

Features are enabled from `/setup` → **Features** and take effect after deployment. AutoMod deletes mass-mention messages and triggers on the sixth message from a member within eight seconds. Kairo requires the Discord privileged intents and channel/role permissions described above. Guild records and feature data are isolated by Discord guild ID.

The source is organized as a modular monolith: Discord gateway code lives under `internal/bot`, setup state and configuration under `internal/modules/setup`, configuration under `internal/config`, and PostgreSQL connectivity and migrations under `internal/database`.
