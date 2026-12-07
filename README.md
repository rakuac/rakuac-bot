# rakuac-bot

Discord bot for a [Raku](https://raku.ac) enterprise. Run it yourself with your own bot token and the API key
of your enterprise.

- `/enterprise info` and `/enterprise list`: name, seats and who is in it
- `/enterprise add` and `/enterprise remove`: add or remove someone by their Discord account
- `/enterprise role`: make someone a member or a manager (owner only)
- `/enterprise autorole-add`: everyone with a Discord role joins on their own, and leaves when the role is
  taken away. Another manager (or the owner) confirms the rule once with `/enterprise autorole-confirm`.
- `/enterprise autorole-remove`: stop that and remove the people the role added
- `/enterprise sync`: compare the roles on this server with the enterprise right now

Everyone on the server sees the command, but Raku checks every use: only the owner and the managers of the
enterprise can change something. Managers change members; only the owner adds, removes or appoints managers.
Answers are only visible to the person who used the command.

## What you need

1. A Raku account with a plan that includes **API access** and **enterprise seats**, and an enterprise
   created in the dashboard.
2. An API key of the owner or a manager: dashboard → Lookup → API keys. Keep it secret.
3. A Discord application with a bot:
   - <https://discord.com/developers/applications> → New Application → Bot → Reset Token.
   - Under *Privileged Gateway Intents* turn on **Server Members Intent** (needed for the role rules).
   - Invite it: OAuth2 → URL Generator → scopes `bot` and `applications.commands`, no extra permissions.

## Run it

With Docker:

```sh
cp .env.example .env   # fill in DISCORD_TOKEN and RAKU_API_KEY
docker compose up -d --build
docker compose logs -f
```

Without Docker (Go 1.26+):

```sh
cp .env.example .env
go run .
```

Set `DISCORD_GUILD_ID` to your server ID while you try it out: then `/enterprise` appears at once. Without it
the command is registered for every server the bot is on, which can take up to an hour the first time.

## How the role rules stay right

The bot reacts when someone gets or loses a role, joins or leaves the server. Every 30 minutes, and when it
starts, it also sends the full list of role holders to Raku, so changes it missed while offline are caught up.
People who were added by hand are never removed by a role rule.

## Development

```sh
go vet ./... && go test ./...
```
