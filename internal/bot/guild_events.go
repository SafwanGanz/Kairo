package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5"
)

func (c *Client) onGuildMemberAdd(s *discordgo.Session, event *discordgo.GuildMemberAdd) {
	if event.Member == nil || event.Member.User == nil || event.Member.GuildID == "" {
		return
	}
	guildID, userID := event.Member.GuildID, event.Member.User.ID
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	securityEnabled, err := c.moduleEnabled(ctx, guildID, "security")
	if err != nil {
		c.log.Error("read security setting for join", "guild_id", guildID, "error", err)
	} else if securityEnabled {
		alerts := make([]string, 0, 3)
		if event.Member.User.Bot {
			alerts = append(alerts, fmt.Sprintf("Bot account <@%s> joined. Verify that the bot is authorized.", userID))
		}
		if createdAt, err := discordgo.SnowflakeTimestamp(userID); err == nil && time.Since(createdAt) < 24*time.Hour {
			alerts = append(alerts, fmt.Sprintf("<@%s> has an account less than 24 hours old. Review manually; Kairo will not automatically ban new accounts.", userID))
		}
		if c.recordJoinAndShouldAlert(guildID, time.Now()) {
			alerts = append(alerts, "A high number of accounts joined in a short period.")
		}
		if len(alerts) > 0 {
			embed := &discordgo.MessageEmbed{
				Title:       "Security review",
				Description: strings.Join(alerts, "\n") + "\nKairo has not automatically banned anyone.",
				Color:       0xED4245,
				Timestamp:   time.Now().UTC().Format(time.RFC3339),
			}
			if err := c.sendAuditEmbed(ctx, guildID, embed); err != nil {
				c.log.Error("send member security alert", "guild_id", guildID, "error", err)
			}
		}
	}

	welcomeEnabled, err := c.moduleEnabled(ctx, guildID, "welcome")
	if err != nil {
		c.log.Error("read welcome setting for join", "guild_id", guildID, "error", err)
	} else if welcomeEnabled {
		c.sendMemberWelcome(s, ctx, guildID, userID)
	}

	loggingEnabled, err := c.moduleEnabled(ctx, guildID, "logging")
	if err != nil {
		c.log.Error("read logging setting for join", "guild_id", guildID, "error", err)
	} else if loggingEnabled {
		embed := &discordgo.MessageEmbed{
			Title:       "Member joined",
			Description: fmt.Sprintf("<@%s> joined the server.", userID),
			Color:       0x57F287,
			Timestamp:   time.Now().UTC().Format(time.RFC3339),
		}
		if err := c.sendAuditEmbed(ctx, guildID, embed); err != nil {
			c.log.Error("log member join", "guild_id", guildID, "user_id", userID, "error", err)
		}
	}
}

func (c *Client) sendMemberWelcome(s *discordgo.Session, ctx context.Context, guildID, userID string) {
	var channelID, template, communityName string
	err := c.db.QueryRow(ctx, `SELECT channels.channel_id,COALESCE(config.configuration->>'welcome_message',''),COALESCE(config.configuration->>'community_name',guilds.name) FROM guild_channels AS channels JOIN guilds ON guilds.discord_id=channels.guild_id LEFT JOIN setup_configurations AS config ON config.guild_id=channels.guild_id WHERE channels.guild_id=$1 AND channels.category_key='information' AND channels.channel_name='👋・welcome' LIMIT 1`, guildID).Scan(&channelID, &template, &communityName)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	}
	if err != nil {
		c.log.Error("load welcome settings for member join", "guild_id", guildID, "error", err)
		return
	}
	content := strings.TrimSpace(strings.NewReplacer(
		"{user}", "<@"+userID+">",
		"{server}", communityName,
	).Replace(template))
	if content == "" {
		return
	}
	_, err = s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content: content,
		AllowedMentions: &discordgo.MessageAllowedMentions{
			Parse: []discordgo.AllowedMentionType{},
			Users: []string{userID},
		},
	})
	if err != nil {
		c.log.Error("send member welcome", "guild_id", guildID, "user_id", userID, "error", err)
	}
}

func (c *Client) recordJoinAndShouldAlert(guildID string, now time.Time) bool {
	c.joinMu.Lock()
	defer c.joinMu.Unlock()
	windowStart := now.Add(-30 * time.Second)
	joins := c.joinTimes[guildID][:0]
	for _, joinedAt := range c.joinTimes[guildID] {
		if joinedAt.After(windowStart) {
			joins = append(joins, joinedAt)
		}
	}
	joins = append(joins, now)
	c.joinTimes[guildID] = joins
	if len(joins) < 10 || now.Sub(c.joinAlertAt[guildID]) < 5*time.Minute {
		return false
	}
	c.joinAlertAt[guildID] = now
	return true
}

func (c *Client) onMessageCreate(s *discordgo.Session, event *discordgo.MessageCreate) {
	if event.Message == nil || event.Author == nil || event.Author.Bot || event.GuildID == "" {
		return
	}
	if s.State == nil || s.State.User == nil {
		c.log.Warn("skip AutoMod because Kairo's gateway identity is unavailable", "guild_id", event.GuildID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	enabled, err := c.moduleEnabled(ctx, event.GuildID, "automod")
	if err != nil {
		c.log.Error("read AutoMod setting", "guild_id", event.GuildID, "error", err)
		return
	}
	if !enabled {
		return
	}
	permissions, err := s.State.UserChannelPermissions(event.Author.ID, event.ChannelID)
	if err != nil {
		c.log.Warn("skip AutoMod because member permissions are unavailable", "guild_id", event.GuildID, "user_id", event.Author.ID, "error", err)
		return
	}
	if permissions&(discordgo.PermissionAdministrator|discordgo.PermissionManageMessages) != 0 {
		return
	}

	mentionSpam := event.MentionEveryone || len(event.Mentions) > 5 || len(event.MentionRoles) > 5
	reason := ""
	if mentionSpam {
		reason = "Mass mention protection"
	} else if len(event.Content) > 0 && c.recordMessageAndShouldDelete(event.GuildID, event.Author.ID, time.Now()) {
		reason = "Message rate limit exceeded"
	}
	if reason == "" {
		return
	}
	if err := s.ChannelMessageDelete(event.ChannelID, event.ID); err != nil {
		c.log.Error("delete AutoMod message", "guild_id", event.GuildID, "channel_id", event.ChannelID, "message_id", event.ID, "error", err)
		return
	}
	var timeoutUntil *time.Time
	if mentionSpam && s.State != nil && s.State.User != nil {
		until := time.Now().Add(time.Minute)
		if err := s.GuildMemberTimeout(event.GuildID, event.Author.ID, &until, discordgo.WithAuditLogReason(reason)); err != nil {
			c.log.Error("apply AutoMod mass-mention timeout", "guild_id", event.GuildID, "user_id", event.Author.ID, "error", err)
		} else {
			timeoutUntil = &until
		}
	}
	caseID, caseErr := c.recordModerationCase(ctx, event.GuildID, s.State.User.ID, event.Author.ID, "automod", reason, timeoutUntil)
	if caseErr != nil {
		c.log.Error("record AutoMod case", "guild_id", event.GuildID, "user_id", event.Author.ID, "error", caseErr)
	}
	description := fmt.Sprintf("Removed a message from <@%s> in <#%s>.\n**Reason:** %s", event.Author.ID, event.ChannelID, reason)
	if caseErr == nil {
		description += fmt.Sprintf("\n**Case:** #%d", caseID)
	}
	embed := &discordgo.MessageEmbed{Title: "AutoMod action", Description: description, Color: 0xED4245, Timestamp: time.Now().UTC().Format(time.RFC3339)}
	if err := c.sendAuditEmbed(ctx, event.GuildID, embed); err != nil {
		c.log.Error("log AutoMod action", "guild_id", event.GuildID, "error", err)
	}
}

func (c *Client) recordMessageAndShouldDelete(guildID, userID string, now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	key := guildID + ":" + userID
	windowStart := now.Add(-8 * time.Second)
	times := c.messageRates[key][:0]
	for _, sentAt := range c.messageRates[key] {
		if sentAt.After(windowStart) {
			times = append(times, sentAt)
		}
	}
	times = append(times, now)
	c.messageRates[key] = times
	if len(c.messageRates) > 5000 && now.After(c.rateCleanupAt) {
		c.rateCleanupAt = now.Add(time.Minute)
		for rateKey, recent := range c.messageRates {
			if len(recent) == 0 || !recent[len(recent)-1].After(windowStart) {
				delete(c.messageRates, rateKey)
			}
		}
	}
	return len(times) == 6
}

func (c *Client) onMessageDelete(s *discordgo.Session, event *discordgo.MessageDelete) {
	if event == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	enabled, err := c.moduleEnabled(ctx, event.GuildID, "logging")
	if err != nil {
		c.log.Error("read logging setting for message delete", "guild_id", event.GuildID, "error", err)
		return
	}
	if !enabled {
		return
	}
	actor := "unknown author"
	if event.Message != nil && event.Message.Author != nil {
		actor = "<@" + event.Message.Author.ID + ">"
	}
	embed := &discordgo.MessageEmbed{
		Title:       "Message deleted",
		Description: fmt.Sprintf("A message by %s was deleted in <#%s>.\nMessage content is not stored by Kairo.", actor, event.ChannelID),
		Color:       0xFAA61A,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}
	if err := c.sendAuditEmbed(ctx, event.GuildID, embed); err != nil {
		c.log.Error("log message deletion", "guild_id", event.GuildID, "error", err)
	}
}

func (c *Client) onChannelCreate(s *discordgo.Session, event *discordgo.ChannelCreate) {
	if event == nil || event.Channel == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.logGuildEvent(s, ctx, event.GuildID, "Channel created", fmt.Sprintf("**%s** (`%s`) was created.", event.Name, event.ID), 0x57F287)
}

func (c *Client) onChannelDelete(s *discordgo.Session, event *discordgo.ChannelDelete) {
	if event == nil || event.Channel == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.db.Exec(ctx, `DELETE FROM guild_channels WHERE guild_id=$1 AND channel_id=$2`, event.GuildID, event.ID); err != nil {
		c.log.Error("remove deleted channel reference", "guild_id", event.GuildID, "channel_id", event.ID, "error", err)
	}
	if _, err := c.db.Exec(ctx, `DELETE FROM guild_welcome_messages WHERE guild_id=$1 AND channel_id=$2`, event.GuildID, event.ID); err != nil {
		c.log.Error("remove deleted welcome message reference", "guild_id", event.GuildID, "channel_id", event.ID, "error", err)
	}
	c.logGuildEvent(s, ctx, event.GuildID, "Channel deleted", fmt.Sprintf("**%s** (`%s`) was deleted.", event.Name, event.ID), 0xED4245)
}

func (c *Client) onGuildRoleCreate(s *discordgo.Session, event *discordgo.GuildRoleCreate) {
	if event == nil || event.GuildRole == nil || event.GuildRole.Role == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.logGuildEvent(s, ctx, event.GuildID, "Role created", fmt.Sprintf("Role **%s** was created.", event.GuildRole.Role.Name), 0x57F287)
}

func (c *Client) onGuildRoleDelete(s *discordgo.Session, event *discordgo.GuildRoleDelete) {
	if event == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.db.Exec(ctx, `DELETE FROM guild_roles WHERE guild_id=$1 AND role_id=$2`, event.GuildID, event.RoleID); err != nil {
		c.log.Error("remove deleted role reference", "guild_id", event.GuildID, "role_id", event.RoleID, "error", err)
	}
	if _, err := c.db.Exec(ctx, `DELETE FROM self_assignable_roles WHERE guild_id=$1 AND role_id=$2`, event.GuildID, event.RoleID); err != nil {
		c.log.Error("remove deleted self-role reference", "guild_id", event.GuildID, "role_id", event.RoleID, "error", err)
	}
	c.logGuildEvent(s, ctx, event.GuildID, "Role deleted", fmt.Sprintf("Role `%s` was deleted.", event.RoleID), 0xED4245)
}

func (c *Client) onGuildMemberRemove(s *discordgo.Session, event *discordgo.GuildMemberRemove) {
	if event == nil || event.Member == nil || event.Member.User == nil || event.Member.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.logGuildEvent(s, ctx, event.Member.GuildID, "Member left", fmt.Sprintf("<@%s> left the server.", event.Member.User.ID), 0xFAA61A)
}

func (c *Client) onGuildBanAdd(s *discordgo.Session, event *discordgo.GuildBanAdd) {
	if event == nil || event.User == nil || event.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.logGuildEvent(s, ctx, event.GuildID, "Member banned", fmt.Sprintf("User `%s` was banned.", event.User.ID), 0xED4245)
}

func (c *Client) logGuildEvent(s *discordgo.Session, ctx context.Context, guildID, title, description string, color int) {
	loggingEnabled, err := c.moduleEnabled(ctx, guildID, "logging")
	if err != nil {
		c.log.Error("read logging setting", "guild_id", guildID, "error", err)
		return
	}
	if !loggingEnabled {
		return
	}
	embed := &discordgo.MessageEmbed{Title: title, Description: description, Color: color, Timestamp: time.Now().UTC().Format(time.RFC3339)}
	if err := c.sendAuditEmbed(ctx, guildID, embed); err != nil {
		c.log.Error("send guild audit event", "guild_id", guildID, "event", title, "error", err)
	}
}
