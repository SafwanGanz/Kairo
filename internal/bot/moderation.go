package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func (c *Client) handleModerationCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Moderation commands can only be used in a server.")
		return
	}
	data := i.ApplicationCommandData()
	action := data.Name
	required := map[string]int64{
		"warn":    discordgo.PermissionManageMessages,
		"timeout": discordgo.PermissionModerateMembers,
		"kick":    discordgo.PermissionKickMembers,
		"ban":     discordgo.PermissionBanMembers,
	}[action]
	if !hasPermission(i.Member.Permissions, required) && !hasPermission(i.Member.Permissions, discordgo.PermissionAdministrator) {
		c.respond(s, i, "You do not have permission to use this moderation command.")
		return
	}
	targetID := stringOption(data.Options, "user")
	if targetID == "" {
		c.respond(s, i, "Select a valid member.")
		return
	}
	var timeoutMinutes int64
	if action == "timeout" {
		var ok bool
		timeoutMinutes, ok = integerOption(data.Options, "minutes")
		if !ok || timeoutMinutes < 1 || timeoutMinutes > 28*24*60 {
			c.respond(s, i, "Timeout duration must be from 1 to 40320 minutes.")
			return
		}
	}
	reason := strings.TrimSpace(stringOption(data.Options, "reason"))
	if reason == "" {
		reason = "No reason provided"
	}
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge moderation command", "action", action, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var expiresAt *time.Time
	switch action {
	case "warn":
	case "timeout":
		until := time.Now().Add(time.Duration(timeoutMinutes) * time.Minute)
		if err := s.GuildMemberTimeout(i.GuildID, targetID, &until, discordgo.WithAuditLogReason(reason)); err != nil {
			c.log.Error("timeout member", "guild_id", i.GuildID, "target_id", targetID, "error", err)
			c.editDeferred(s, i, "Discord could not apply the timeout. Check Kairo's permissions and role hierarchy.")
			return
		}
		expiresAt = &until
	case "kick":
		if err := s.GuildMemberDeleteWithReason(i.GuildID, targetID, reason); err != nil {
			c.log.Error("kick member", "guild_id", i.GuildID, "target_id", targetID, "error", err)
			c.editDeferred(s, i, "Discord could not kick that member. Check Kairo's permissions and role hierarchy.")
			return
		}
	case "ban":
		if err := s.GuildBanCreateWithReason(i.GuildID, targetID, reason, 0); err != nil {
			c.log.Error("ban member", "guild_id", i.GuildID, "target_id", targetID, "error", err)
			c.editDeferred(s, i, "Discord could not ban that member. Check Kairo's permissions and role hierarchy.")
			return
		}
	default:
		c.editDeferred(s, i, "Unsupported moderation action.")
		return
	}

	caseID, err := c.recordModerationCase(ctx, i.GuildID, i.Member.User.ID, targetID, action, reason, expiresAt)
	if err != nil {
		c.log.Error("record moderation action", "guild_id", i.GuildID, "action", action, "target_id", targetID, "error", err)
		c.editDeferred(s, i, "The Discord action was applied, but its moderation case could not be saved. Notify an administrator.")
		return
	}
	embed := &discordgo.MessageEmbed{
		Title:       "Moderation case #" + fmt.Sprint(caseID),
		Description: fmt.Sprintf("**Action:** %s\n**Target:** <@%s>\n**Moderator:** <@%s>\n**Reason:** %s", action, targetID, i.Member.User.ID, reason),
		Color:       0xED4245,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}
	if err := c.sendAuditEmbed(ctx, i.GuildID, embed); err != nil {
		c.log.Error("log moderation action", "guild_id", i.GuildID, "case_id", caseID, "error", err)
	}
	c.editDeferred(s, i, fmt.Sprintf("%s applied. Moderation case #%d recorded.", strings.ToUpper(action[:1])+action[1:], caseID))
}
