package bot

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/rakuac/rakuac-bot/internal/raku"
)

type call struct{ Add, Remove []string }

func fakeAPI(t *testing.T) (*raku.Client, func() []call) {
	var mu sync.Mutex
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c call
		json.NewDecoder(r.Body).Decode(&c)
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		w.Write([]byte(`{"added":[],"removed":[],"skipped":[]}`))
	}))
	t.Cleanup(srv.Close)
	return raku.New(srv.URL, "raku_x"), func() []call { mu.Lock(); defer mu.Unlock(); return calls }
}

func TestApplyRoles(t *testing.T) {
	api, calls := fakeAPI(t)
	yes := "1"
	b := &Bot{API: api, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), rules: []raku.RoleRule{
		{ID: 1, GuildID: "g", RoleID: "staff", ConfirmedBy: &yes},
		{ID: 2, GuildID: "g", RoleID: "pending"},                      // not confirmed: ignored
		{ID: 3, GuildID: "other", RoleID: "staff", ConfirmedBy: &yes}, // other server: ignored
	}}

	b.applyRoles("g", "u", []string{"x"}, []string{"x", "staff"}, true) // gained
	b.applyRoles("g", "u", []string{"staff"}, []string{"staff"}, true)  // unchanged: no call
	b.applyRoles("g", "u", []string{"staff"}, nil, true)                // lost
	b.applyRoles("g", "u", nil, []string{"pending"}, false)             // unknown before: applied as "has not"

	got := calls()
	if len(got) != 3 {
		t.Fatalf("calls: %+v", got)
	}
	if len(got[0].Add) != 1 || len(got[1].Remove) != 1 || len(got[2].Remove) != 1 {
		t.Fatalf("calls: %+v", got)
	}
}

func TestCommandFitsDiscordLimits(t *testing.T) {
	c := Command()
	if len(c.Options) > 25 {
		t.Fatal("too many subcommands")
	}
	for _, o := range c.Options {
		if len(o.Name) > 32 || len(o.Description) > 100 || o.Description == "" {
			t.Errorf("option %q", o.Name)
		}
		for _, p := range o.Options {
			if len(p.Description) > 100 {
				t.Errorf("option %s.%s description too long", o.Name, p.Name)
			}
		}
	}
}
