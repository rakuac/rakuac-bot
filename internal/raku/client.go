// Package raku talks to the Raku API with an enterprise API key.
package raku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client calls the Raku API. Key is the API key of the enterprise owner or a manager.
type Client struct {
	BaseURL string // like https://raku.ac/api/v1
	Key     string
	HTTP    *http.Client
}

func New(baseURL, key string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Key: key, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// Error is an answer with an error code from the API, like "enterprise_manager_only".
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string { return fmt.Sprintf("raku: %d %s", e.Status, e.Code) }

type Enterprise struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	OwnerDiscordID string `json:"ownerDiscordId"`
	OwnerName      string `json:"ownerName"`
}

type Member struct {
	DiscordID  string `json:"discordId"`
	Role       string `json:"role"`
	Source     string `json:"source"`
	Name       string `json:"name"`
	HasAccount bool   `json:"hasAccount"`
}

type RoleRule struct {
	ID          int64   `json:"id"`
	GuildID     string  `json:"guildId"`
	RoleID      string  `json:"roleId"`
	CreatedBy   string  `json:"createdBy"`
	ConfirmedBy *string `json:"confirmedBy"`
}

func (r RoleRule) Confirmed() bool { return r.ConfirmedBy != nil }

// State is GET /enterprise.
type State struct {
	Enterprise Enterprise `json:"enterprise"`
	Role       string     `json:"role"`
	Seats      int        `json:"seats"`
	Used       int        `json:"used"`
	Active     bool       `json:"active"`
	Members    []Member   `json:"members"`
	RoleRules  []RoleRule `json:"roleRules"`
}

type Skipped struct {
	DiscordID string `json:"discordId"`
	Reason    string `json:"reason"`
}

// SyncResult is what a role sync changed.
type SyncResult struct {
	Added   []string  `json:"added"`
	Removed []string  `json:"removed"`
	Skipped []Skipped `json:"skipped"`
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("User-Agent", "rakuac-bot")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = http.StatusText(res.StatusCode)
		}
		return &Error{Status: res.StatusCode, Code: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *Client) Enterprise(ctx context.Context) (*State, error) {
	var s State
	if err := c.do(ctx, http.MethodGet, "/enterprise", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// AddMember adds a Discord account; role is "member" or "manager". actor is who used the command.
func (c *Client) AddMember(ctx context.Context, discordID, role, actor string) error {
	return c.do(ctx, http.MethodPost, "/enterprise/members", map[string]string{"discordId": discordID, "role": role, "actor": actor}, nil)
}

func (c *Client) RemoveMember(ctx context.Context, discordID, actor string) error {
	return c.do(ctx, http.MethodPost, "/enterprise/members/"+url.PathEscape(discordID)+"/remove", map[string]string{"actor": actor}, nil)
}

func (c *Client) SetRole(ctx context.Context, discordID, role, actor string) error {
	return c.do(ctx, http.MethodPost, "/enterprise/members/"+url.PathEscape(discordID)+"/role", map[string]string{"role": role, "actor": actor}, nil)
}

func (c *Client) AddRoleRule(ctx context.Context, guildID, roleID, actor string) (*RoleRule, error) {
	var out struct {
		RoleRule RoleRule `json:"roleRule"`
	}
	if err := c.do(ctx, http.MethodPost, "/enterprise/role-rules", map[string]string{"guildId": guildID, "roleId": roleID, "actor": actor}, &out); err != nil {
		return nil, err
	}
	return &out.RoleRule, nil
}

func (c *Client) ConfirmRoleRule(ctx context.Context, id int64, actor string) error {
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/enterprise/role-rules/%d/confirm", id), map[string]string{"actor": actor}, nil)
}

func (c *Client) DeleteRoleRule(ctx context.Context, id int64, actor string) error {
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/enterprise/role-rules/%d/delete", id), map[string]string{"actor": actor}, nil)
}

// SyncRole sends the full list of people with the role; people the rule added who are not in it are removed.
func (c *Client) SyncRole(ctx context.Context, guildID, roleID string, members []string) (*SyncResult, error) {
	if members == nil {
		members = []string{}
	}
	var out SyncResult
	err := c.do(ctx, http.MethodPost, "/enterprise/role-sync", map[string]any{"guildId": guildID, "roleId": roleID, "members": members}, &out)
	return &out, err
}

// ChangeRole adds or removes single people, for role changes as they happen.
func (c *Client) ChangeRole(ctx context.Context, guildID, roleID string, add, remove []string) (*SyncResult, error) {
	var out SyncResult
	err := c.do(ctx, http.MethodPost, "/enterprise/role-sync", map[string]any{"guildId": guildID, "roleId": roleID, "add": nonNil(add), "remove": nonNil(remove)}, &out)
	return &out, err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
