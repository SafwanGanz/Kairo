package bot

import "github.com/bwmarrin/discordgo"

func communityCommands() []*discordgo.ApplicationCommand {
	return []*discordgo.ApplicationCommand{
		{
			Name:                     "selfrole",
			Description:              "Manage or use the self-assignable role menu",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionManageRoles),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "add",
					Description: "Add a safe role to the self-role menu",
					Options: []*discordgo.ApplicationCommandOption{{
						Type: discordgo.ApplicationCommandOptionRole, Name: "role", Description: "Role members may assign to themselves", Required: true,
					}},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "remove",
					Description: "Remove a role from the self-role menu",
					Options: []*discordgo.ApplicationCommandOption{{
						Type: discordgo.ApplicationCommandOptionRole, Name: "role", Description: "Role to remove", Required: true,
					}},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "panel",
					Description: "Post the persistent self-role menu in this channel",
				},
			},
		},
		{
			Name:        "poll",
			Description: "Create a community poll with up to five choices",
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionString, Name: "question", Description: "What should the community decide?", Required: true, MaxLength: 250},
				{Type: discordgo.ApplicationCommandOptionString, Name: "options", Description: "Choices separated by | (default: Yes | No)", Required: false, MaxLength: 400},
			},
		},
		{
			Name:        "poll-close",
			Description: "Close a poll you created, or moderate another poll",
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionString, Name: "poll_id", Description: "Poll ID shown on the poll", Required: true, MinLength: intPointer(32), MaxLength: 32},
			},
		},
		{
			Name:        "suggest",
			Description: "Submit a community suggestion",
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionString, Name: "idea", Description: "Describe your suggestion", Required: true, MinLength: intPointer(5), MaxLength: 1500},
			},
		},
		{
			Name:                     "suggestion-status",
			Description:              "Accept or decline a community suggestion",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionManageMessages),
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionString, Name: "suggestion_id", Description: "Suggestion ID shown on its post", Required: true, MinLength: intPointer(32), MaxLength: 32},
				{Type: discordgo.ApplicationCommandOptionString, Name: "status", Description: "Decision", Required: true, Choices: []*discordgo.ApplicationCommandOptionChoice{
					{Name: "Accept", Value: "accepted"},
					{Name: "Decline", Value: "declined"},
				}},
			},
		},
		{
			Name:                     "warn",
			Description:              "Record a moderation warning",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionManageMessages),
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Member to warn", Required: true},
				{Type: discordgo.ApplicationCommandOptionString, Name: "reason", Description: "Reason for the warning", Required: true, MaxLength: 500},
			},
		},
		{
			Name:                     "timeout",
			Description:              "Temporarily prevent a member from chatting",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionModerateMembers),
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Member to timeout", Required: true},
				{Type: discordgo.ApplicationCommandOptionInteger, Name: "minutes", Description: "Duration from 1 to 40320 minutes", Required: true, MinValue: floatPointer(1), MaxValue: 40320},
				{Type: discordgo.ApplicationCommandOptionString, Name: "reason", Description: "Reason for the timeout", Required: true, MaxLength: 500},
			},
		},
		{
			Name:                     "kick",
			Description:              "Remove a member from this server",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionKickMembers),
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Member to kick", Required: true},
				{Type: discordgo.ApplicationCommandOptionString, Name: "reason", Description: "Reason for the kick", Required: true, MaxLength: 500},
			},
		},
		{
			Name:                     "ban",
			Description:              "Ban a member from this server",
			DefaultMemberPermissions: permissionPointer(discordgo.PermissionBanMembers),
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Member to ban", Required: true},
				{Type: discordgo.ApplicationCommandOptionString, Name: "reason", Description: "Reason for the ban", Required: true, MaxLength: 500},
			},
		},
	}
}

func floatPointer(value float64) *float64 { return &value }
