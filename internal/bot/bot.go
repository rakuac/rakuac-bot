// Package bot is the Discord side: the /enterprise command and the role sync.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/rakuac/rakuac-bot/internal/raku"
)

// Every so often the bot reads the rules again and compares every confirmed role with the server, so changes
// it missed while it was offline are caught up.
const (
	refreshEvery  = 5 * time.Minute
	fullSyncEvery = 30 * time.Minute
)

type Bot struct {
	S       *discordgo.Session
	API     *raku.Client
	Log     *slog.Logger
	GuildID string // where to register the command; "" registers it globally

	mu    sync.Mutex
	rules []raku.RoleRule
}

// Run registers the command, starts the role sync and blocks until ctx ends.
func (b *Bot) Run(ctx context.Context) error {
	b.S.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers
	b.S.AddHandler(b.onInteraction)
	b.S.AddHandler(b.onMemberUpdate)
	b.S.AddHandler(b.onMemberAdd)
	b.S.AddHandler(b.onMemberRemove)
	if err := b.S.Open(); err != nil {
		return fmt.Errorf("discord: %w", err)
	}
	defer b.S.Close()

	if _, err := b.S.ApplicationCommandBulkOverwrite(b.S.State.User.ID, b.GuildID, []*discordgo.ApplicationCommand{Command()}); err != nil {
		return fmt.Errorf("register commands: %w", err)
	}
	b.Log.Info("bot ready", "user", b.S.State.User.Username)

	b.refresh(ctx)
	b.fullSync(ctx)
	refresh, full := time.NewTicker(refreshEvery), time.NewTicker(fullSyncEvery)
	defer refresh.Stop()
	defer full.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-refresh.C:
			b.refresh(ctx)
		case <-full.C:
			b.fullSync(ctx)
		}
	}
}

// refresh reads the role rules of the enterprise.
func (b *Bot) refresh(ctx context.Context) {
	st, err := b.API.Enterprise(ctx)
	if err != nil {
		b.Log.Warn("could not read the enterprise", "err", err)
		return
	}
	b.mu.Lock()
	b.rules = st.RoleRules
	b.mu.Unlock()
}

// confirmedRules are the rules that act on a server.
func (b *Bot) confirmedRules(guildID string) []raku.RoleRule {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []raku.RoleRule
	for _, r := range b.rules {
		if r.Confirmed() && r.GuildID == guildID {
			out = append(out, r)
		}
	}
	return out
}

func (b *Bot) allConfirmed() []raku.RoleRule {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []raku.RoleRule
	for _, r := range b.rules {
		if r.Confirmed() {
			out = append(out, r)
		}
	}
	return out
}

// fullSync sends, for every confirmed rule, everyone on the server who has the role.
func (b *Bot) fullSync(ctx context.Context) {
	for _, r := range b.allConfirmed() {
		ids, err := b.holders(r.GuildID, r.RoleID)
		if err != nil {
			b.Log.Warn("could not list the server members", "guild", r.GuildID, "err", err)
			continue
		}
		res, err := b.API.SyncRole(ctx, r.GuildID, r.RoleID, ids)
		if err != nil {
			b.Log.Warn("role sync failed", "guild", r.GuildID, "role", r.RoleID, "err", err)
			continue
		}
		if len(res.Added)+len(res.Removed)+len(res.Skipped) > 0 {
			b.Log.Info("role sync", "guild", r.GuildID, "role", r.RoleID, "added", len(res.Added), "removed", len(res.Removed), "skipped", len(res.Skipped))
		}
	}
}

// holders lists the members of a server with a role (needs the Server Members intent).
func (b *Bot) holders(guildID, roleID string) ([]string, error) {
	ids := []string{}
	after := ""
	for {
		page, err := b.S.GuildMembers(guildID, after, 1000)
		if err != nil {
			return nil, err
		}
		for _, m := range page {
			if m.User != nil && !m.User.Bot && slices.Contains(m.Roles, roleID) {
				ids = append(ids, m.User.ID)
			}
		}
		if len(page) < 1000 {
			return ids, nil
		}
		after = page[len(page)-1].User.ID
	}
}

// ---------- role changes as they happen ----------

func (b *Bot) onMemberUpdate(_ *discordgo.Session, m *discordgo.GuildMemberUpdate) {
	if m.Member == nil || m.User == nil || m.User.Bot {
		return
	}
	var before []string
	if m.BeforeUpdate != nil {
		before = m.BeforeUpdate.Roles
	}
	b.applyRoles(m.GuildID, m.User.ID, before, m.Roles, m.BeforeUpdate != nil)
}

func (b *Bot) onMemberAdd(_ *discordgo.Session, m *discordgo.GuildMemberAdd) {
	if m.Member == nil || m.User == nil || m.User.Bot {
		return
	}
	b.applyRoles(m.GuildID, m.User.ID, nil, m.Roles, true)
}

func (b *Bot) onMemberRemove(_ *discordgo.Session, m *discordgo.GuildMemberRemove) {
	if m.Member == nil || m.User == nil {
		return
	}
	for _, r := range b.confirmedRules(m.GuildID) {
		b.change(r, nil, []string{m.User.ID})
	}
}

// applyRoles adds or removes a person for each rule whose role they gained or lost. Without the roles from
// before (not cached), every rule is applied; the API ignores what does not change anything.
func (b *Bot) applyRoles(guildID, userID string, before, after []string, knowBefore bool) {
	for _, r := range b.confirmedRules(guildID) {
		had, has := slices.Contains(before, r.RoleID), slices.Contains(after, r.RoleID)
		switch {
		case knowBefore && had == has:
		case has:
			b.change(r, []string{userID}, nil)
		default:
			b.change(r, nil, []string{userID})
		}
	}
}

func (b *Bot) change(r raku.RoleRule, add, remove []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := b.API.ChangeRole(ctx, r.GuildID, r.RoleID, add, remove)
	if err != nil {
		b.Log.Warn("role change failed", "guild", r.GuildID, "role", r.RoleID, "err", err)
		return
	}
	for _, s := range res.Skipped {
		b.Log.Info("not added", "user", s.DiscordID, "reason", s.Reason)
	}
}

// ---------- /enterprise ----------

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type != discordgo.InteractionApplicationCommand || i.ApplicationCommandData().Name != CommandName {
		return
	}
	if i.Member == nil || i.Member.User == nil {
		reply(s, i, "Use this command on a server.")
		return
	}
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		return
	}
	sub := data.Options[0]
	actor := i.Member.User.ID

	// answer first: Discord waits only 3 seconds, the API and a role sync can take longer
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		b.Log.Warn("could not answer", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	text := b.run(ctx, s, i.GuildID, actor, sub)
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &text}); err != nil {
		b.Log.Warn("could not answer", "err", err)
	}
}

func opt(sub *discordgo.ApplicationCommandInteractionDataOption, name string) *discordgo.ApplicationCommandInteractionDataOption {
	for _, o := range sub.Options {
		if o.Name == name {
			return o
		}
	}
	return nil
}

func (b *Bot) run(ctx context.Context, s *discordgo.Session, guildID, actor string, sub *discordgo.ApplicationCommandInteractionDataOption) string {
	switch sub.Name {
	case "info":
		st, err := b.API.Enterprise(ctx)
		if err != nil {
			return explain(err)
		}
		return info(st)

	case "list":
		st, err := b.API.Enterprise(ctx)
		if err != nil {
			return explain(err)
		}
		return list(st)

	case "add":
		user := opt(sub, "user").UserValue(nil).ID
		role := "member"
		if o := opt(sub, "role"); o != nil {
			role = o.StringValue()
		}
		if err := b.API.AddMember(ctx, user, role, actor); err != nil {
			return explain(err)
		}
		return fmt.Sprintf("<@%s> is now a %s of the enterprise.", user, role)

	case "remove":
		user := opt(sub, "user").UserValue(nil).ID
		if err := b.API.RemoveMember(ctx, user, actor); err != nil {
			return explain(err)
		}
		return fmt.Sprintf("<@%s> was removed from the enterprise.", user)

	case "role":
		user := opt(sub, "user").UserValue(nil).ID
		role := opt(sub, "role").StringValue()
		if err := b.API.SetRole(ctx, user, role, actor); err != nil {
			return explain(err)
		}
		return fmt.Sprintf("<@%s> is now a %s.", user, role)

	case "autorole-add":
		role := opt(sub, "role").RoleValue(nil, guildID).ID
		r, err := b.API.AddRoleRule(ctx, guildID, role, actor)
		if err != nil {
			return explain(err)
		}
		b.refresh(ctx)
		return fmt.Sprintf("Rule #%d: everyone with <@&%s> joins the enterprise once another manager confirms it with `/enterprise autorole-confirm`.", r.ID, role)

	case "autorole-confirm", "autorole-remove":
		role := opt(sub, "role").RoleValue(nil, guildID).ID
		st, err := b.API.Enterprise(ctx)
		if err != nil {
			return explain(err)
		}
		var rule *raku.RoleRule
		for k := range st.RoleRules {
			if st.RoleRules[k].GuildID == guildID && st.RoleRules[k].RoleID == role {
				rule = &st.RoleRules[k]
			}
		}
		if rule == nil {
			return fmt.Sprintf("There is no rule for <@&%s> on this server.", role)
		}
		if sub.Name == "autorole-remove" {
			if err := b.API.DeleteRoleRule(ctx, rule.ID, actor); err != nil {
				return explain(err)
			}
			b.refresh(ctx)
			return fmt.Sprintf("The rule for <@&%s> is gone, and so are the people it added.", role)
		}
		if err := b.API.ConfirmRoleRule(ctx, rule.ID, actor); err != nil {
			return explain(err)
		}
		b.refresh(ctx)
		ids, err := b.holders(guildID, role)
		if err != nil {
			return fmt.Sprintf("Confirmed. The bot could not read the server members yet (%v); it tries again within %s.", err, fullSyncEvery)
		}
		res, err := b.API.SyncRole(ctx, guildID, role, ids)
		if err != nil {
			return "Confirmed, but the first sync failed: " + explain(err)
		}
		return fmt.Sprintf("Confirmed. %s", summary(res))

	case "sync":
		b.refresh(ctx)
		rules := b.confirmedRules(guildID)
		if len(rules) == 0 {
			return "No confirmed role rule on this server."
		}
		var out []string
		for _, r := range rules {
			ids, err := b.holders(guildID, r.RoleID)
			if err != nil {
				return fmt.Sprintf("Could not read the server members: %v", err)
			}
			res, err := b.API.SyncRole(ctx, guildID, r.RoleID, ids)
			if err != nil {
				return explain(err)
			}
			out = append(out, fmt.Sprintf("<@&%s>: %s", r.RoleID, summary(res)))
		}
		return strings.Join(out, "\n")
	}
	return "Unknown command."
}

func info(st *raku.State) string {
	status := "active"
	if !st.Active {
		status = "paused (the owner's plan has no enterprise seats)"
	}
	return fmt.Sprintf("**%s** · owner <@%s> · %d of %d seats · %s\nYour key acts as **%s**.",
		st.Enterprise.Name, st.Enterprise.OwnerDiscordID, st.Used, st.Seats, status, st.Role)
}

func list(st *raku.State) string {
	if len(st.Members) == 0 {
		return info(st) + "\n\nNo members yet."
	}
	var sb strings.Builder
	sb.WriteString(info(st) + "\n")
	for _, m := range st.Members {
		line := fmt.Sprintf("\n<@%s> · %s", m.DiscordID, m.Role)
		if m.Source == "role" {
			line += " · by role"
		}
		if !m.HasAccount {
			line += " · no Raku account yet"
		}
		if sb.Len()+len(line) > 1900 {
			sb.WriteString("\n…")
			break
		}
		sb.WriteString(line)
	}
	return sb.String()
}

func summary(r *raku.SyncResult) string {
	s := fmt.Sprintf("%d added, %d removed", len(r.Added), len(r.Removed))
	if n := len(r.Skipped); n > 0 {
		s += fmt.Sprintf(", %d skipped (no free seats or in another enterprise)", n)
	}
	return s + "."
}

// explain turns an API error into a sentence for Discord.
func explain(err error) string {
	var e *raku.Error
	if !errors.As(err, &e) {
		return "Raku could not be reached. Try again later."
	}
	switch e.Code {
	case "enterprise_manager_only":
		return "Only the owner and managers of the enterprise can do that."
	case "enterprise_owner_only":
		return "Only the owner of the enterprise can do that."
	case "no_seats":
		return "The enterprise has no free seats."
	case "already_in_enterprise":
		return "This person is already in an enterprise."
	case "not_found":
		return "This person is not in the enterprise."
	case "no_enterprise":
		return "The API key of this bot belongs to no enterprise."
	case "enterprise_inactive":
		return "The enterprise is paused: the owner's plan has no enterprise seats."
	case "no_api_access", "bad_api_key":
		return "The bot's API key no longer works. The owner needs a plan with API access and a valid key."
	case "role_rule_exists":
		return "There is already a rule for this role."
	case "already_confirmed":
		return "This rule is already confirmed."
	case "confirm_by_someone_else":
		return "Another manager or the owner has to confirm a rule you made."
	case "role_rule_not_confirmed":
		return "The rule still needs to be confirmed."
	case "rate_limited":
		return "Too many requests. Try again in a minute."
	}
	return "Raku said: " + e.Code
}

func reply(s *discordgo.Session, i *discordgo.InteractionCreate, text string) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: text, Flags: discordgo.MessageFlagsEphemeral},
	})
}
