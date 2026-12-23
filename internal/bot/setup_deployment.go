package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	setupmodule "github.com/safwanganz/Kairo/internal/modules/setup"
)

func (c *Client) deploySetup(s *discordgo.Session, interaction *discordgo.InteractionCreate, setup setupmodule.Session) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	if err := c.setup.BeginDeploy(ctx, setup); err != nil {
		c.finishInteraction(s, interaction, "Setup could not start deployment: "+err.Error())
		return
	}
	failures := make([]string, 0)
	var welcomeChannel *discordgo.Channel
	welcomeChannelVisible := false
	appendFailure := func(key, kind string, id string, err error) {
		if err == nil {
			return
		}
		failures = append(failures, key+": "+err.Error())
		if recErr := c.setup.RecordOperation(ctx, setup.ID, key, kind, id, err); recErr != nil {
			c.log.Error("record failed setup operation", "operation", key, "error", recErr)
		}
	}
	botPermissions, err := c.botGuildPermissions(s, setup.GuildID)
	if err != nil {
		failures = append(failures, "permission check: "+err.Error())
	} else if botPermissions&discordgo.PermissionAdministrator == 0 && botPermissions&(discordgo.PermissionManageChannels|discordgo.PermissionManageRoles) != (discordgo.PermissionManageChannels|discordgo.PermissionManageRoles) {
		failures = append(failures, "Kairo needs Manage Channels and Manage Roles permissions to deploy this structure")
	}
	if len(failures) == 0 {
		roles, roleErr := s.GuildRoles(setup.GuildID)
		if roleErr != nil {
			failures = append(failures, "read server roles: "+roleErr.Error())
		} else {
			roleByName := map[string]*discordgo.Role{}
			for _, role := range roles {
				roleByName[role.Name] = role
			}
			colors := []int{0x9B59B6, 0x5865F2, 0xE74C3C, 0x2ECC71, 0xF1C40F, 0x57F287, 0x95A5A6, 0x3498DB, 0x99AAB5}
			for index, name := range setup.Configuration.Roles {
				role := roleByName[name]
				if role == nil {
					color := colors[index%len(colors)]
					no := false
					role, err = s.GuildRoleCreate(setup.GuildID, &discordgo.RoleParams{Name: name, Color: &color, Hoist: &no, Permissions: permissionPointer(0), Mentionable: &no})
					if err != nil {
						appendFailure("role:"+name, "role", "", err)
						continue
					}
					roleByName[name] = role
				}
				if _, err = c.db.Exec(ctx, `INSERT INTO guild_roles(guild_id,role_id,role_name,managed_by_setup,updated_at) VALUES ($1,$2,$3,true,now()) ON CONFLICT(guild_id,role_id) DO UPDATE SET role_name=EXCLUDED.role_name,managed_by_setup=true,updated_at=now()`, setup.GuildID, role.ID, role.Name); err != nil {
					appendFailure("store-role:"+name, "role", role.ID, err)
					continue
				}
				if err = c.setup.RecordOperation(ctx, setup.ID, "role:"+name, "role", role.ID, nil); err != nil {
					failures = append(failures, err.Error())
				}
			}
		}
	}
	if len(failures) == 0 {
		channels, channelErr := s.GuildChannels(setup.GuildID)
		if channelErr != nil {
			failures = append(failures, "read server channels: "+channelErr.Error())
		} else {
			channelByName := map[string][]*discordgo.Channel{}
			for _, channel := range channels {
				channelByName[channel.Name] = append(channelByName[channel.Name], channel)
			}
			for _, category := range setup.Configuration.Categories {
				categoryID := ""
				for _, existing := range channelByName[category.Name] {
					if existing.Type == discordgo.ChannelTypeGuildCategory {
						categoryID = existing.ID
						break
					}
				}
				if categoryID == "" {
					data := discordgo.GuildChannelCreateData{Name: category.Name, Type: discordgo.ChannelTypeGuildCategory}
					if category.Key == "staff" {
						overwrites, err := c.staffOverwrites(s, setup.GuildID)
						if err != nil {
							appendFailure("staff-overwrites", "category", "", err)
							continue
						}
						data.PermissionOverwrites = overwrites
					}
					created, createErr := s.GuildChannelCreateComplex(setup.GuildID, data)
					if createErr != nil {
						appendFailure("category:"+category.Key, "category", "", createErr)
						continue
					}
					categoryID = created.ID
					channelByName[category.Name] = append(channelByName[category.Name], created)
				}
				if err := c.storeSetupChannel(ctx, setup, category.Key, category.Name, categoryID, discordgo.ChannelTypeGuildCategory); err != nil {
					appendFailure("store-category:"+category.Key, "category", categoryID, err)
				} else if err := c.setup.RecordOperation(ctx, setup.ID, "category:"+category.Key, "category", categoryID, nil); err != nil {
					failures = append(failures, err.Error())
				}
				for _, template := range category.Channels {
					var channelID string
					var channel *discordgo.Channel
					for _, existing := range channelByName[template.Name] {
						if existing.Type == discordgo.ChannelType(template.Type) && existing.ParentID == categoryID {
							channelID = existing.ID
							channel = existing
							break
						}
					}
					if channelID == "" {
						created, createErr := s.GuildChannelCreateComplex(setup.GuildID, discordgo.GuildChannelCreateData{Name: template.Name, Type: discordgo.ChannelType(template.Type), ParentID: categoryID})
						if createErr != nil {
							appendFailure("channel:"+category.Key+":"+template.Name, "channel", "", createErr)
							continue
						}
						channelID = created.ID
						channel = created
						channelByName[template.Name] = append(channelByName[template.Name], created)
					}
					if category.Key == "information" && template.Name == "👋・welcome" && template.Type == int(discordgo.ChannelTypeGuildText) {
						welcomeChannel = channel
					}
					if category.Key == "information" && isPublicInformationChannel(template.Name) {
						if err := makeChannelVisibleToEveryone(s, setup.GuildID, channel); err != nil {
							appendFailure("public-channel:"+template.Name, "channel", channelID, err)
						} else if template.Name == "👋・welcome" {
							welcomeChannelVisible = true
						}
					}
					if err := c.storeSetupChannel(ctx, setup, category.Key, template.Name, channelID, discordgo.ChannelType(template.Type)); err != nil {
						appendFailure("store-channel:"+category.Key+":"+template.Name, "channel", channelID, err)
					} else if err := c.setup.RecordOperation(ctx, setup.ID, "channel:"+category.Key+":"+template.Name, "channel", channelID, nil); err != nil {
						failures = append(failures, err.Error())
					}
				}
			}
		}
	}
	welcomeMessagePublished := false
	if welcomeChannel != nil && welcomeChannelVisible && setup.Configuration.Features["welcome"] {
		published, err := c.publishWelcomeMessage(ctx, s, setup, welcomeChannel)
		if err != nil {
			appendFailure("welcome-message", "message", welcomeChannel.ID, err)
		} else {
			welcomeMessagePublished = published
		}
	}
	if err := c.setup.Finish(ctx, setup.ID, setup.GuildID, setup.Configuration, failures); err != nil {
		c.log.Error("finish setup deployment", "session_id", setup.ID, "error", err)
		failures = append(failures, "save deployment result: "+err.Error())
	} else {
		c.invalidateFeatureCache(setup.GuildID)
	}
	if len(failures) == 0 {
		message := fmt.Sprintf("Kairo created or reused %d categories, %d channels and %d roles. Selected features are now active.", len(setup.Configuration.Categories), channelCount(setup.Configuration), len(setup.Configuration.Roles))
		if welcomeMessagePublished {
			message += " The welcome channel is public and its welcome message is visible to everyone."
		}
		c.finishInteraction(s, interaction, message)
	} else {
		c.finishInteraction(s, interaction, "Setup partially deployed. Successful resources were retained and a retry will reuse matching names. Failures:\n• "+strings.Join(failures, "\n• "))
	}
}

func (c *Client) publishWelcomeMessage(ctx context.Context, s *discordgo.Session, setup setupmodule.Session, channel *discordgo.Channel) (bool, error) {
	content := welcomeMessageContent(setup.Configuration.WelcomeMessage, setup.Configuration.CommunityName)
	if content == "" {
		return false, nil
	}
	channelID, messageID, found, err := c.setup.GetWelcomeMessage(ctx, setup.GuildID)
	if err != nil {
		return false, err
	}

	var message *discordgo.Message
	if found && channelID == channel.ID {
		edit := discordgo.NewMessageEdit(channel.ID, messageID).SetContent(content)
		edit.AllowedMentions = &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
		message, err = s.ChannelMessageEditComplex(edit)
		if err != nil {
			var restError *discordgo.RESTError
			if !errors.As(err, &restError) || restError.Message == nil || restError.Message.Code != discordgo.ErrCodeUnknownMessage {
				return false, fmt.Errorf("update welcome message: %w", err)
			}
		}
	}
	if message == nil {
		message, err = s.ChannelMessageSendComplex(channel.ID, &discordgo.MessageSend{
			Content: content,
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{},
			},
		})
		if err != nil {
			return false, fmt.Errorf("send welcome message: %w", err)
		}
	}
	if err := c.setup.SaveWelcomeMessage(ctx, setup.GuildID, channel.ID, message.ID); err != nil {
		return false, err
	}
	if err := c.setup.RecordOperation(ctx, setup.ID, "welcome-message", "message", message.ID, nil); err != nil {
		return false, err
	}
	return true, nil
}

func makeChannelVisibleToEveryone(s *discordgo.Session, guildID string, channel *discordgo.Channel) error {
	allow, deny := everyoneReadPermissions(channel.PermissionOverwrites, guildID)
	if err := s.ChannelPermissionSet(channel.ID, guildID, discordgo.PermissionOverwriteTypeRole, allow, deny); err != nil {
		return fmt.Errorf("make channel %q visible to everyone: %w", channel.Name, err)
	}
	return nil
}

func everyoneReadPermissions(overwrites []*discordgo.PermissionOverwrite, guildID string) (int64, int64) {
	var allow, deny int64
	for _, overwrite := range overwrites {
		if overwrite.Type == discordgo.PermissionOverwriteTypeRole && overwrite.ID == guildID {
			allow = overwrite.Allow
			deny = overwrite.Deny
			break
		}
	}
	publicRead := int64(discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory)
	return allow | publicRead, deny &^ publicRead
}

func isPublicInformationChannel(name string) bool {
	switch name {
	case "📜・rules", "📢・announcements", "👋・welcome", "🎭・get-roles", "📌・server-updates":
		return true
	default:
		return false
	}
}

func welcomeMessageContent(message, communityName string) string {
	return strings.TrimSpace(strings.NewReplacer(
		"{user}", "everyone",
		"{server}", communityName,
	).Replace(message))
}

func channelCount(configuration setupmodule.Configuration) int {
	count := 0
	for _, category := range configuration.Categories {
		count += len(category.Channels)
	}
	return count
}

func (c *Client) botGuildPermissions(s *discordgo.Session, guildID string) (int64, error) {
	if s.State == nil || s.State.User == nil {
		return 0, fmt.Errorf("Kairo gateway identity is unavailable")
	}
	member, err := s.GuildMember(guildID, s.State.User.ID)
	if err != nil {
		return 0, fmt.Errorf("read Kairo's server roles: %w", err)
	}
	roles, err := s.GuildRoles(guildID)
	if err != nil {
		return 0, fmt.Errorf("read server role permissions: %w", err)
	}
	roleByID := map[string]*discordgo.Role{}
	for _, role := range roles {
		roleByID[role.ID] = role
	}
	var permissions int64
	for _, roleID := range member.Roles {
		if role := roleByID[roleID]; role != nil {
			permissions |= role.Permissions
		}
	}
	return permissions, nil
}

func (c *Client) staffOverwrites(s *discordgo.Session, guildID string) ([]*discordgo.PermissionOverwrite, error) {
	if s.State == nil || s.State.User == nil {
		return nil, fmt.Errorf("Kairo's gateway identity is unavailable")
	}
	roles, err := s.GuildRoles(guildID)
	if err != nil {
		return nil, fmt.Errorf("read roles for staff permissions: %w", err)
	}
	botMember, err := s.GuildMember(guildID, s.State.User.ID)
	if err != nil {
		return nil, fmt.Errorf("read Kairo's roles for staff permissions: %w", err)
	}
	allowed := []string{"♛ 𝙊𝙒𝙉𝙀𝙍", "✦ 𝘼𝘿𝙈𝙄𝙉", "⚔ 𝙈𝙊𝘿", "🛡 𝙎𝙐𝙋𝙋𝙊𝙍𝙏"}
	overwriteByID := map[string]*discordgo.PermissionOverwrite{
		guildID: {ID: guildID, Type: discordgo.PermissionOverwriteTypeRole, Deny: discordgo.PermissionViewChannel},
	}
	for _, role := range roles {
		for _, name := range allowed {
			if role.Name == name {
				overwriteByID[role.ID] = &discordgo.PermissionOverwrite{ID: role.ID, Type: discordgo.PermissionOverwriteTypeRole, Allow: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionReadMessageHistory}
			}
		}
	}
	for _, roleID := range botMember.Roles {
		if roleID == guildID {
			continue
		}
		overwrite := overwriteByID[roleID]
		if overwrite == nil {
			overwrite = &discordgo.PermissionOverwrite{ID: roleID, Type: discordgo.PermissionOverwriteTypeRole}
			overwriteByID[roleID] = overwrite
		}
		overwrite.Allow |= discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionReadMessageHistory
	}
	overwrites := make([]*discordgo.PermissionOverwrite, 0, len(overwriteByID))
	for _, overwrite := range overwriteByID {
		overwrites = append(overwrites, overwrite)
	}
	return overwrites, nil
}

func (c *Client) storeSetupChannel(ctx context.Context, setup setupmodule.Session, key, name, id string, kind discordgo.ChannelType) error {
	_, err := c.db.Exec(ctx, `INSERT INTO guild_channels(guild_id,channel_id,channel_name,channel_type,category_key,managed_by_setup,updated_at) VALUES ($1,$2,$3,$4,$5,true,now()) ON CONFLICT(guild_id,channel_id) DO UPDATE SET channel_name=EXCLUDED.channel_name,channel_type=EXCLUDED.channel_type,category_key=EXCLUDED.category_key,managed_by_setup=true,updated_at=now()`, setup.GuildID, id, name, int16(kind), key)
	return err
}

func (c *Client) finishInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &content}); err != nil {
		c.log.Error("report setup deployment", "error", err)
	}
}
