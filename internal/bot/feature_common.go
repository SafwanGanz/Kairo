package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5"
)

type moduleCacheEntry struct {
	enabled bool
	expires time.Time
}

func (c *Client) moduleEnabled(ctx context.Context, guildID, module string) (bool, error) {
	key := guildID + ":" + module
	now := time.Now()
	c.featureMu.RLock()
	entry, ok := c.featureCache[key]
	c.featureMu.RUnlock()
	if ok && now.Before(entry.expires) {
		return entry.enabled, nil
	}

	var enabled bool
	err := c.db.QueryRow(ctx, `SELECT enabled FROM guild_modules WHERE guild_id=$1 AND module_key=$2`, guildID, module).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		enabled = false
	} else if err != nil {
		return false, fmt.Errorf("load %s feature setting: %w", module, err)
	}
	c.featureMu.Lock()
	c.featureCache[key] = moduleCacheEntry{enabled: enabled, expires: now.Add(30 * time.Second)}
	c.featureMu.Unlock()
	return enabled, nil
}

func (c *Client) invalidateFeatureCache(guildID string) {
	prefix := guildID + ":"
	c.featureMu.Lock()
	defer c.featureMu.Unlock()
	for key := range c.featureCache {
		if strings.HasPrefix(key, prefix) {
			delete(c.featureCache, key)
		}
	}
}

func (c *Client) requireModuleDeferred(s *discordgo.Session, ctx context.Context, i *discordgo.InteractionCreate, module string) bool {
	enabled, err := c.moduleEnabled(ctx, i.GuildID, module)
	if err != nil {
		c.log.Error("read feature setting", "guild_id", i.GuildID, "module", module, "error", err)
		c.editDeferred(s, i, "Kairo could not read this feature's settings. Please retry.")
		return false
	}
	if !enabled {
		c.editDeferred(s, i, "This feature is disabled. A server administrator can enable it in `/setup` under Features.")
		return false
	}
	return true
}

func stringOption(options []*discordgo.ApplicationCommandInteractionDataOption, name string) string {
	for _, option := range options {
		if option.Name == name {
			value, _ := option.Value.(string)
			return value
		}
	}
	return ""
}

func integerOption(options []*discordgo.ApplicationCommandInteractionDataOption, name string) (int64, bool) {
	for _, option := range options {
		if option.Name != name {
			continue
		}
		switch value := option.Value.(type) {
		case float64:
			return int64(value), true
		case int64:
			return value, true
		case int:
			return int64(value), true
		}
	}
	return 0, false
}

func randomID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate ID: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}

func (c *Client) recordModerationCase(ctx context.Context, guildID, moderatorID, targetID, action, reason string, expiresAt *time.Time) (int64, error) {
	var caseID int64
	err := c.db.QueryRow(ctx, `INSERT INTO moderation_cases(guild_id,moderator_id,target_id,action,reason,expires_at) VALUES ($1,$2,$3,$4,$5,$6) RETURNING case_id`, guildID, moderatorID, targetID, action, reason, expiresAt).Scan(&caseID)
	if err != nil {
		return 0, fmt.Errorf("record moderation case: %w", err)
	}
	return caseID, nil
}

func (c *Client) sendAuditEmbed(ctx context.Context, guildID string, embed *discordgo.MessageEmbed) error {
	var channelID string
	err := c.db.QueryRow(ctx, `SELECT channel_id FROM guild_channels WHERE guild_id=$1 AND category_key='staff' AND channel_name='📋・logs' LIMIT 1`, guildID).Scan(&channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.log.Info("audit event has no configured logs channel", "guild_id", guildID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("find audit log channel: %w", err)
	}
	if _, err := c.session.ChannelMessageSendEmbed(channelID, embed); err != nil {
		return fmt.Errorf("send audit log: %w", err)
	}
	return nil
}

func (c *Client) deferEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	})
}

func (c *Client) editDeferred(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &content}); err != nil {
		c.log.Error("update deferred interaction", "error", err)
	}
}
