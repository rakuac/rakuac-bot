// rakuac-bot manages a Raku enterprise from Discord. Configuration comes from the environment or a .env file:
//
//	DISCORD_TOKEN   bot token from the Discord developer portal
//	RAKU_API_KEY    API key of the enterprise owner or a manager (starts with raku_)
//	RAKU_API_URL    optional, default https://raku.ac/api/v1
//	DISCORD_GUILD_ID optional: register /enterprise only on this server (shows up at once)
package main

import (
	"bufio"
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/bwmarrin/discordgo"
	"github.com/rakuac/rakuac-bot/internal/bot"
	"github.com/rakuac/rakuac-bot/internal/raku"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	loadDotenv(".env")

	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	key := strings.TrimSpace(os.Getenv("RAKU_API_KEY"))
	base := strings.TrimSpace(os.Getenv("RAKU_API_URL"))
	if base == "" {
		base = "https://raku.ac/api/v1"
	}
	if token == "" || !strings.HasPrefix(key, "raku_") {
		log.Error("set DISCORD_TOKEN and RAKU_API_KEY (see .env.example)")
		os.Exit(2)
	}

	s, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Error("discord", "err", err)
		os.Exit(1)
	}
	b := &bot.Bot{S: s, API: raku.New(base, key), Log: log, GuildID: strings.TrimSpace(os.Getenv("DISCORD_GUILD_ID"))}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := b.Run(ctx); err != nil {
		log.Error("bot stopped", "err", err)
		os.Exit(1)
	}
}

// loadDotenv sets KEY=VALUE lines from path for keys that are not set yet. A missing file is fine.
func loadDotenv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}
