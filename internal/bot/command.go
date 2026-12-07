package bot

import "github.com/bwmarrin/discordgo"

const CommandName = "enterprise"

// Command is /enterprise. Everyone on the server sees it; Raku checks on every use whether the person who used
// it is the owner or a manager of the enterprise.
func Command() *discordgo.ApplicationCommand {
	no := false
	user := func(desc string) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: desc, Required: true}
	}
	role := func(desc string) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Description: desc, Required: true}
	}
	sub := func(name, desc string, opts ...*discordgo.ApplicationCommandOption) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionSubCommand, Name: name, Description: desc, Options: opts}
	}
	roles := []*discordgo.ApplicationCommandOptionChoice{{Name: "member", Value: "member"}, {Name: "manager", Value: "manager"}}
	return &discordgo.ApplicationCommand{
		Name:         CommandName,
		Description:  "Manage your Raku enterprise",
		DMPermission: &no,
		Options: []*discordgo.ApplicationCommandOption{
			sub("info", "Name, owner and free seats"),
			sub("list", "Who is in the enterprise"),
			sub("add", "Add someone",
				user("Who to add"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "role", Description: "member (default) or manager (owner only)", Choices: roles}),
			sub("remove", "Remove someone", user("Who to remove")),
			sub("role", "Make someone a member or a manager (owner only)",
				user("Whose role to change"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "role", Description: "The new role", Required: true, Choices: roles}),
			sub("autorole-add", "Everyone with this role joins on their own (another manager confirms)", role("The Discord role")),
			sub("autorole-confirm", "Confirm a role rule another manager made", role("The Discord role")),
			sub("autorole-remove", "Stop adding people by this role and remove the ones it added", role("The Discord role")),
			sub("sync", "Compare the roles on this server with the enterprise now"),
		},
	}
}
