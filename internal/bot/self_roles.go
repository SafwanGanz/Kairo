package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func (c *Client) handleSelfRoleCommand(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	if i.GuildID == "" || i.Member == nil || len(i.ApplicationCommandData().Options) == 0 {
		c.respond(s, i, "Self-role commands can only be used in a server.")
		return true
	}
	if !hasPermission(i.Member.Permissions, discordgo.PermissionManageRoles) && !hasPermission(i.Member.Permissions, discordgo.PermissionAdministrator) {
		c.respond(s, i, "Manage Roles permission is required.")
		return true
	}
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge self-role command", "error", err)
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !c.requireModuleDeferred(s, ctx, i, "self_roles") {
		return true
	}

	subcommand := i.ApplicationCommandData().Options[0]
	switch subcommand.Name {
	case "add":
		c.addSelfRole(s, i, ctx, stringOption(subcommand.Options, "role"))
	case "remove":
		c.removeSelfRole(s, i, ctx, stringOption(subcommand.Options, "role"))
	case "panel":
		c.postSelfRolePanel(s, i, ctx)
	default:
		c.editDeferred(s, i, "Unknown self-role action.")
	}
	return true
}

func (c *Client) addSelfRole(s *discordgo.Session, i *discordgo.InteractionCreate, ctx context.Context, roleID string) {
	role, err := c.safeSelfRole(s, i.GuildID, roleID)
	if err != nil {
		c.editDeferred(s, i, err.Error())
		return
	}
	var count int
	if err := c.db.QueryRow(ctx, `SELECT count(*) FROM self_assignable_roles WHERE guild_id=$1`, i.GuildID).Scan(&count); err != nil {
		c.log.Error("count self-assignable roles", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not check the self-role menu size.")
		return
	}
	var alreadyAdded bool
	if err := c.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM self_assignable_roles WHERE guild_id=$1 AND role_id=$2)`, i.GuildID, role.ID).Scan(&alreadyAdded); err != nil {
		c.log.Error("check self-assignable role", "guild_id", i.GuildID, "role_id", role.ID, "error", err)
		c.editDeferred(s, i, "Could not check whether that role is already listed.")
		return
	}
	if count >= 25 && !alreadyAdded {
		c.editDeferred(s, i, "The self-role menu supports up to 25 roles. Remove one before adding another.")
		return
	}
	_, err = c.db.Exec(ctx, `INSERT INTO self_assignable_roles(guild_id,role_id,created_by) VALUES ($1,$2,$3) ON CONFLICT(guild_id,role_id) DO NOTHING`, i.GuildID, role.ID, i.Member.User.ID)
	if err != nil {
		c.log.Error("add self-assignable role", "guild_id", i.GuildID, "role_id", role.ID, "error", err)
		c.editDeferred(s, i, "Could not add that role to the self-role menu.")
		return
	}
	c.editDeferred(s, i, fmt.Sprintf("**%s** is available in the self-role menu.", role.Name))
}

func (c *Client) removeSelfRole(s *discordgo.Session, i *discordgo.InteractionCreate, ctx context.Context, roleID string) {
	command, err := c.db.Exec(ctx, `DELETE FROM self_assignable_roles WHERE guild_id=$1 AND role_id=$2`, i.GuildID, roleID)
	if err != nil {
		c.log.Error("remove self-assignable role", "guild_id", i.GuildID, "role_id", roleID, "error", err)
		c.editDeferred(s, i, "Could not remove that role from the self-role menu.")
		return
	}
	if command.RowsAffected() == 0 {
		c.editDeferred(s, i, "That role is not in the self-role menu.")
		return
	}
	c.editDeferred(s, i, "Role removed from the self-role menu. Existing member roles were not changed.")
}

func (c *Client) postSelfRolePanel(s *discordgo.Session, i *discordgo.InteractionCreate, ctx context.Context) {
	rows, err := c.db.Query(ctx, `SELECT role_id FROM self_assignable_roles WHERE guild_id=$1 ORDER BY created_at,role_id LIMIT 25`, i.GuildID)
	if err != nil {
		c.log.Error("load self-role menu", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not load the self-role menu.")
		return
	}
	defer rows.Close()
	ids := make([]string, 0, 25)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			c.editDeferred(s, i, "Could not read the self-role menu.")
			return
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		c.log.Error("read self-role menu", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not read the self-role menu.")
		return
	}
	roles, err := s.GuildRoles(i.GuildID)
	if err != nil {
		c.log.Error("load server roles for self-role menu", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not load server roles.")
		return
	}
	if s.State == nil || s.State.User == nil {
		c.editDeferred(s, i, "Kairo's identity is not available.")
		return
	}
	botMember, err := s.GuildMember(i.GuildID, s.State.User.ID)
	if err != nil {
		c.log.Error("load Kairo's roles for self-role menu", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not check Kairo's role hierarchy.")
		return
	}
	roleByID := make(map[string]*discordgo.Role, len(roles))
	for _, role := range roles {
		roleByID[role.ID] = role
	}
	options := make([]discordgo.SelectMenuOption, 0, len(ids))
	for _, id := range ids {
		role := roleByID[id]
		if !canBotManageSelfRole(role, roles, botMember) {
			continue
		}
		options = append(options, discordgo.SelectMenuOption{Label: role.Name, Value: role.ID, Description: "Click to add or remove this role"})
	}
	if len(options) == 0 {
		c.editDeferred(s, i, "Add at least one safe, manageable role with `/selfrole add` first.")
		return
	}
	_, err = s.ChannelMessageSendComplex(i.ChannelID, &discordgo.MessageSend{
		Content: "Choose a role below to add it or remove it from your account.",
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{
				MenuType:    discordgo.StringSelectMenu,
				CustomID:    "sr:" + i.GuildID + ":toggle",
				Placeholder: "Choose a role to toggle",
				MinValues:   intPointer(1),
				MaxValues:   1,
				Options:     options,
			},
		}}},
	})
	if err != nil {
		c.log.Error("post self-role panel", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not post the self-role panel. Check that Kairo can send messages in this channel.")
		return
	}
	c.editDeferred(s, i, "Self-role panel posted.")
}

func (c *Client) safeSelfRole(s *discordgo.Session, guildID, roleID string) (*discordgo.Role, error) {
	if roleID == "" || roleID == guildID {
		return nil, fmt.Errorf("The @everyone role cannot be self-assigned.")
	}
	if s.State == nil || s.State.User == nil {
		return nil, fmt.Errorf("Kairo's identity is not available.")
	}
	roles, err := s.GuildRoles(guildID)
	if err != nil {
		return nil, fmt.Errorf("Could not load server roles: %w", err)
	}
	var role *discordgo.Role
	for _, candidate := range roles {
		if candidate.ID == roleID {
			role = candidate
			break
		}
	}
	if role == nil {
		return nil, fmt.Errorf("Could not find that role.")
	}
	if role.Managed || !safeSelfRolePermissions(role) {
		return nil, fmt.Errorf("That role is managed by an integration or has elevated permissions, so it cannot be self-assigned.")
	}
	member, err := s.GuildMember(guildID, s.State.User.ID)
	if err != nil {
		return nil, fmt.Errorf("Could not check Kairo's role hierarchy: %w", err)
	}
	if !canBotManageSelfRole(role, roles, member) {
		return nil, fmt.Errorf("Kairo cannot manage that role. Move it below Kairo's highest role.")
	}
	return role, nil
}

func canBotManageSelfRole(role *discordgo.Role, roles []*discordgo.Role, botMember *discordgo.Member) bool {
	if role == nil || role.Managed || !safeSelfRolePermissions(role) || botMember == nil {
		return false
	}
	positions := make(map[string]int, len(roles))
	for _, candidate := range roles {
		positions[candidate.ID] = candidate.Position
	}
	highest := -1
	for _, roleID := range botMember.Roles {
		if position, ok := positions[roleID]; ok && position > highest {
			highest = position
		}
	}
	return highest >= 0 && role.Position < highest
}

func safeSelfRolePermissions(role *discordgo.Role) bool {
	const elevated = int64(discordgo.PermissionAdministrator |
		discordgo.PermissionManageGuild |
		discordgo.PermissionManageRoles |
		discordgo.PermissionManageChannels |
		discordgo.PermissionKickMembers |
		discordgo.PermissionBanMembers |
		discordgo.PermissionModerateMembers |
		discordgo.PermissionManageMessages |
		discordgo.PermissionManageNicknames |
		discordgo.PermissionManageWebhooks |
		discordgo.PermissionManageThreads |
		discordgo.PermissionManageEvents |
		discordgo.PermissionManageGuildExpressions |
		discordgo.PermissionCreateGuildExpressions |
		discordgo.PermissionCreateEvents |
		discordgo.PermissionMentionEveryone)
	return role.Permissions&elevated == 0
}

func (c *Client) handleSelfRoleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, parts []string) bool {
	if len(parts) != 3 || parts[0] != "sr" {
		return false
	}
	if i.GuildID == "" || i.GuildID != parts[1] || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "This role menu is not valid in this context.")
		return true
	}
	values := i.MessageComponentData().Values
	if len(values) != 1 {
		c.respond(s, i, "Choose exactly one role.")
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge self-role selection", "error", err)
		return true
	}
	if !c.requireModuleDeferred(s, ctx, i, "self_roles") {
		return true
	}
	var exists bool
	if err := c.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM self_assignable_roles WHERE guild_id=$1 AND role_id=$2)`, i.GuildID, values[0]).Scan(&exists); err != nil {
		c.log.Error("validate self-role selection", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not validate that role selection.")
		return true
	}
	if !exists {
		c.editDeferred(s, i, "That role is no longer available in this menu.")
		return true
	}
	role, err := c.safeSelfRole(s, i.GuildID, values[0])
	if err != nil {
		c.editDeferred(s, i, err.Error())
		return true
	}
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		c.log.Error("load member for self-role toggle", "guild_id", i.GuildID, "user_id", i.Member.User.ID, "error", err)
		c.editDeferred(s, i, "Could not read your server roles.")
		return true
	}
	hasRole := false
	for _, memberRole := range member.Roles {
		if memberRole == role.ID {
			hasRole = true
			break
		}
	}
	if hasRole {
		err = s.GuildMemberRoleRemove(i.GuildID, member.User.ID, role.ID)
	} else {
		err = s.GuildMemberRoleAdd(i.GuildID, member.User.ID, role.ID)
	}
	if err != nil {
		c.log.Error("toggle self-assignable role", "guild_id", i.GuildID, "user_id", member.User.ID, "role_id", role.ID, "error", err)
		c.editDeferred(s, i, "Discord could not update that role. Kairo may be missing Manage Roles permission or the role may be above its highest role.")
		return true
	}
	action := "Added"
	if hasRole {
		action = "Removed"
	}
	c.editDeferred(s, i, fmt.Sprintf("%s **%s**.", action, strings.TrimSpace(role.Name)))
	return true
}
