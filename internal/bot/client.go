package bot

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5/pgxpool"
	setupmodule "github.com/safwanganz/Kairo/internal/modules/setup"
)

type Client struct {
	session *discordgo.Session
	db      *pgxpool.Pool
	log     *slog.Logger
	setup   *setupmodule.Service

	featureMu     sync.RWMutex
	featureCache  map[string]moduleCacheEntry
	rateMu        sync.Mutex
	messageRates  map[string][]time.Time
	rateCleanupAt time.Time
	joinMu        sync.Mutex
	joinTimes     map[string][]time.Time
	joinAlertAt   map[string]time.Time
}

func previewComponents(id string) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			button("Deploy Setup", "ks:"+id+":deploy", discordgo.SuccessButton),
			button("Edit Configuration", "ks:"+id+":back", discordgo.SecondaryButton),
			button("Cancel", "ks:"+id+":cancel", discordgo.DangerButton),
		}},
	}
}

func New(token string, db *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, fmt.Errorf("create Discord session: %w", err)
	}
	s.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers | discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent | discordgo.IntentsGuildBans
	c := &Client{
		session:      s,
		db:           db,
		log:          log,
		setup:        setupmodule.NewService(db),
		featureCache: make(map[string]moduleCacheEntry),
		messageRates: make(map[string][]time.Time),
		joinTimes:    make(map[string][]time.Time),
		joinAlertAt:  make(map[string]time.Time),
	}
	s.AddHandler(c.onReady)
	s.AddHandler(c.onGuildCreate)
	s.AddHandler(c.onGuildMemberAdd)
	s.AddHandler(c.onGuildMemberRemove)
	s.AddHandler(c.onMessageCreate)
	s.AddHandler(c.onMessageDelete)
	s.AddHandler(c.onChannelCreate)
	s.AddHandler(c.onChannelDelete)
	s.AddHandler(c.onGuildRoleCreate)
	s.AddHandler(c.onGuildRoleDelete)
	s.AddHandler(c.onGuildBanAdd)
	s.AddHandler(c.onInteraction)
	return c, nil
}

func (c *Client) Start() error {
	if err := c.session.Open(); err != nil {
		return fmt.Errorf("open Discord gateway: %w", err)
	}
	return nil
}

func (c *Client) Close() error { return c.session.Close() }

func (c *Client) onReady(s *discordgo.Session, event *discordgo.Ready) {
	commands := []*discordgo.ApplicationCommand{
		{Name: "ping", Description: "Check whether Kairo is responding"},
		{Name: "about", Description: "Show information about Kairo"},
		{Name: "setup", Description: "Configure this server with the Kairo setup wizard", DefaultMemberPermissions: permissionPointer(discordgo.PermissionAdministrator)},
	}
	commands = append(commands, communityCommands()...)
	registered, err := s.ApplicationCommandBulkOverwrite(event.User.ID, "", commands)
	if err != nil {
		c.log.Error("register application commands", "error", err)
		return
	}
	c.log.Info("Discord gateway ready", "bot_id", event.User.ID, "guild_count", len(event.Guilds), "commands_registered", len(registered))
}

func (c *Client) onGuildCreate(_ *discordgo.Session, event *discordgo.GuildCreate) {
	if event.Guild == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5_000_000_000)
	defer cancel()
	_, err := c.db.Exec(ctx, `INSERT INTO guilds(discord_id, name) VALUES ($1, $2) ON CONFLICT (discord_id) DO UPDATE SET name=EXCLUDED.name, updated_at=now()`, event.ID, event.Name)
	if err != nil {
		c.log.Error("upsert guild", "guild_id", event.ID, "error", err)
		return
	}
	_, err = c.db.Exec(ctx, `INSERT INTO guild_settings(guild_id) VALUES ($1) ON CONFLICT (guild_id) DO NOTHING`, event.ID)
	if err != nil {
		c.log.Error("initialize guild settings", "guild_id", event.ID, "error", err)
	}
}

func (c *Client) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		name := i.ApplicationCommandData().Name
		if name == "setup" {
			c.startSetup(s, i)
			return
		}
		if c.handleCommunityCommand(s, i) {
			return
		}
		content := map[string]string{"ping": "Pong!", "about": "Kairo is a Discord server management platform."}[name]
		if content != "" {
			c.respond(s, i, content)
		}
	case discordgo.InteractionMessageComponent:
		c.handleSetupComponent(s, i)
		c.handleCommunityComponent(s, i)
	case discordgo.InteractionModalSubmit:
		c.handleSetupModal(s, i)
	}
}

func permissionPointer(value int64) *int64 { return &value }
func intPointer(value int) *int            { return &value }

func (c *Client) startSetup(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || !hasPermission(i.Member.Permissions, discordgo.PermissionAdministrator) {
		c.respond(s, i, "Only a server administrator can start setup.")
		return
	}
	name := i.GuildID
	if s.State != nil {
		if guild, err := s.State.Guild(i.GuildID); err == nil && guild.Name != "" {
			name = guild.Name
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.db.Exec(ctx, `INSERT INTO guilds(discord_id,name) VALUES ($1,$2) ON CONFLICT(discord_id) DO UPDATE SET name=EXCLUDED.name,updated_at=now()`, i.GuildID, name); err != nil {
		c.log.Error("prepare setup guild", "guild_id", i.GuildID, "error", err)
		c.respond(s, i, "Kairo could not prepare this server in the database. Please retry.")
		return
	}
	session, err := c.setup.StartOrResume(ctx, i.GuildID, i.Member.User.ID, name)
	if err != nil {
		c.log.Error("start setup", "guild_id", i.GuildID, "error", err)
		c.respond(s, i, "A setup session is already active for another administrator, or Kairo could not start setup.")
		return
	}
	if session.Status == "deploying" {
		c.respond(s, i, "A setup deployment is already in progress. Run `/setup` again after it finishes.")
		return
	}
	if err := s.InteractionRespond(i.Interaction, setupMessage(overview(session), overviewComponents(session.ID))); err != nil {
		c.log.Error("respond with setup panel", "error", err)
	}
}

func hasPermission(value, permission int64) bool { return value&permission != 0 }

func (c *Client) handleSetupComponent(s *discordgo.Session, i *discordgo.InteractionCreate) {
	parts := strings.Split(i.MessageComponentData().CustomID, ":")
	if len(parts) != 3 || parts[0] != "ks" {
		return
	}
	session, ok := c.authorizedSetupSession(i, parts[1])
	if !ok {
		c.respond(s, i, "This setup control is expired or belongs to another administrator.")
		return
	}
	action := parts[2]
	switch action {
	case "community":
		modal := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseModal, Data: &discordgo.InteractionResponseData{CustomID: "ks:" + session.ID + ":community_save", Title: "Community identity", Components: []discordgo.MessageComponent{
			discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{CustomID: "name", Label: "Community display name", Style: discordgo.TextInputShort, Value: session.Configuration.CommunityName, MaxLength: 100, Required: true}}},
			discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{CustomID: "description", Label: "Description", Style: discordgo.TextInputParagraph, Value: session.Configuration.Description, MaxLength: 4000, Required: false}}},
			discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{CustomID: "welcome", Label: "Welcome message", Style: discordgo.TextInputParagraph, Value: session.Configuration.WelcomeMessage, MaxLength: 2000, Required: false}}},
		}}}
		if err := s.InteractionRespond(i.Interaction, modal); err != nil {
			c.log.Error("open setup modal", "error", err)
		}
	case "channels":
		options := make([]discordgo.SelectMenuOption, 0, len(setupmodule.DefaultConfiguration(session.Configuration.CommunityName).Categories))
		for _, category := range setupmodule.DefaultConfiguration(session.Configuration.CommunityName).Categories {
			selected := false
			for _, configured := range session.Configuration.Categories {
				if configured.Key == category.Key {
					selected = true
				}
			}
			options = append(options, discordgo.SelectMenuOption{Label: category.Key, Value: category.Key, Description: category.Name, Default: selected})
		}
		component := discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu, CustomID: "ks:" + session.ID + ":choose_channels", Placeholder: "Choose categories to include", MinValues: intPointer(0), MaxValues: len(options), Options: options}}}
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseUpdateMessage, Data: &discordgo.InteractionResponseData{Content: overview(session) + "\n\nSelect categories to include. Existing channels with matching names will be reused.", Components: []discordgo.MessageComponent{component, backRow(session.ID)}}}); err != nil {
			c.log.Error("show category selector", "error", err)
		}
	case "choose_channels":
		chosen := map[string]bool{}
		for _, value := range i.MessageComponentData().Values {
			chosen[value] = true
		}
		defaults := setupmodule.DefaultConfiguration(session.Configuration.CommunityName).Categories
		categories := make([]setupmodule.Category, 0, len(chosen))
		for _, category := range defaults {
			if chosen[category.Key] {
				categories = append(categories, category)
			}
		}
		session.Configuration.Categories = categories
		c.saveAndShow(s, i, session)
	case "roles":
		if len(session.Configuration.Roles) > 0 {
			session.Configuration.Roles = nil
		} else {
			session.Configuration.Roles = setupmodule.DefaultConfiguration(session.Configuration.CommunityName).Roles
		}
		c.saveAndShow(s, i, session)
	case "features":
		options := []discordgo.SelectMenuOption{
			{Label: "Welcome and onboarding", Value: "welcome", Default: session.Configuration.Features["welcome"]},
			{Label: "Self-assignable roles", Value: "self_roles", Default: session.Configuration.Features["self_roles"]},
			{Label: "Polls", Value: "polls", Default: session.Configuration.Features["polls"]},
			{Label: "Suggestions", Value: "suggestions", Default: session.Configuration.Features["suggestions"]},
			{Label: "Auto moderation", Value: "automod", Default: session.Configuration.Features["automod"]},
			{Label: "Security monitoring", Value: "security", Default: session.Configuration.Features["security"]},
			{Label: "Audit logging", Value: "logging", Default: session.Configuration.Features["logging"]},
		}
		component := discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu, CustomID: "ks:" + session.ID + ":choose_features", Placeholder: "Select features to enable", MinValues: intPointer(0), MaxValues: len(options), Options: options}}}
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseUpdateMessage, Data: &discordgo.InteractionResponseData{Content: overview(session) + "\n\nSelected features activate after setup deployment. Only selected modules will run.", Components: []discordgo.MessageComponent{component, backRow(session.ID)}}}); err != nil {
			c.log.Error("show feature selector", "error", err)
		}
	case "choose_features":
		features := map[string]bool{}
		for _, value := range i.MessageComponentData().Values {
			features[value] = true
		}
		session.Configuration.Features = features
		c.saveAndShow(s, i, session)
	case "roles_toggle":
		if len(session.Configuration.Roles) > 0 {
			session.Configuration.Roles = nil
		} else {
			session.Configuration.Roles = setupmodule.DefaultConfiguration(session.Configuration.CommunityName).Roles
		}
		c.saveAndShow(s, i, session)
	case "preview":
		if err := s.InteractionRespond(i.Interaction, setupMessage(preview(session), previewComponents(session.ID))); err != nil {
			c.log.Error("show setup preview", "error", err)
		}
	case "deploy":
		if err := session.Configuration.Validate(); err != nil {
			c.respond(s, i, "Setup configuration needs attention: "+err.Error())
			return
		}
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			c.log.Error("acknowledge setup deploy", "error", err)
			return
		}
		go c.deploySetup(s, i, session)
	case "cancel":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.setup.Cancel(ctx, session); err != nil {
			c.editSetup(s, i, "Could not cancel this setup: "+err.Error(), nil)
			return
		}
		c.editSetup(s, i, "Setup cancelled. No server resources were changed.", nil)
	case "back":
		c.editSetup(s, i, overview(session), overviewComponents(session.ID))
	}
}

func (c *Client) handleSetupModal(s *discordgo.Session, i *discordgo.InteractionCreate) {
	parts := strings.Split(i.ModalSubmitData().CustomID, ":")
	if len(parts) != 3 || parts[0] != "ks" || parts[2] != "community_save" {
		return
	}
	session, ok := c.authorizedSetupSession(i, parts[1])
	if !ok {
		c.respond(s, i, "This setup form is expired or belongs to another administrator.")
		return
	}
	for _, row := range i.ModalSubmitData().Components {
		if action, ok := row.(discordgo.ActionsRow); ok {
			for _, component := range action.Components {
				if input, ok := component.(discordgo.TextInput); ok {
					switch input.CustomID {
					case "name":
						session.Configuration.CommunityName = input.Value
					case "description":
						session.Configuration.Description = input.Value
					case "welcome":
						session.Configuration.WelcomeMessage = input.Value
					}
				}
			}
		}
	}
	c.saveAndShow(s, i, session)
}

func (c *Client) authorizedSetupSession(i *discordgo.InteractionCreate, id string) (setupmodule.Session, bool) {
	if i.GuildID == "" || i.Member == nil || !hasPermission(i.Member.Permissions, discordgo.PermissionAdministrator) {
		return setupmodule.Session{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := c.setup.Get(ctx, id)
	return session, err == nil && session.GuildID == i.GuildID && session.AdministratorID == i.Member.User.ID
}

func (c *Client) saveAndShow(s *discordgo.Session, i *discordgo.InteractionCreate, session setupmodule.Session) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.setup.Save(ctx, session); err != nil {
		c.editSetup(s, i, "Could not save setup: "+err.Error(), overviewComponents(session.ID))
		return
	}
	c.editSetup(s, i, overview(session), overviewComponents(session.ID))
}

func (c *Client) respond(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: content, Flags: discordgo.MessageFlagsEphemeral}}); err != nil {
		c.log.Error("respond to interaction", "error", err)
	}
}
func (c *Client) editSetup(s *discordgo.Session, i *discordgo.InteractionCreate, content string, components []discordgo.MessageComponent) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseUpdateMessage, Data: &discordgo.InteractionResponseData{Content: content, Components: components}}); err != nil {
		c.log.Error("update setup panel", "error", err)
	}
}
func setupMessage(content string, components []discordgo.MessageComponent) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: content, Flags: discordgo.MessageFlagsEphemeral, Components: components}}
}
func button(label, id string, style discordgo.ButtonStyle) discordgo.MessageComponent {
	return discordgo.Button{Label: label, CustomID: id, Style: style}
}
func overviewComponents(id string) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{button("Community", "ks:"+id+":community", discordgo.PrimaryButton), button("Channels", "ks:"+id+":channels", discordgo.SecondaryButton), button("Roles", "ks:"+id+":roles_toggle", discordgo.SecondaryButton), button("Features", "ks:"+id+":features", discordgo.SecondaryButton), button("Preview", "ks:"+id+":preview", discordgo.SecondaryButton)}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{button("Cancel setup", "ks:"+id+":cancel", discordgo.DangerButton)}},
	}
}
func backRow(id string) discordgo.MessageComponent {
	return discordgo.ActionsRow{Components: []discordgo.MessageComponent{button("Back to overview", "ks:"+id+":back", discordgo.SecondaryButton)}}
}
func overview(s setupmodule.Session) string {
	return fmt.Sprintf("**KAIRO SETUP**\nServer: **%s**\n\nConfigure community identity, server structure, roles and feature settings. Progress is saved and this panel can be resumed with `/setup`.\n\nCategories: **%d** · Starter roles: **%d** · Theme: **%s**", s.Configuration.CommunityName, len(s.Configuration.Categories), len(s.Configuration.Roles), s.Configuration.Theme)
}
func preview(s setupmodule.Session) string {
	channels := 0
	voices := 0
	for _, category := range s.Configuration.Categories {
		for _, channel := range category.Channels {
			channels++
			if channel.Type == 2 {
				voices++
			}
		}
	}
	features := make([]string, 0)
	for name, enabled := range s.Configuration.Features {
		if enabled {
			features = append(features, name)
		}
	}
	sort.Strings(features)
	return fmt.Sprintf("**KAIRO SETUP — FINAL REVIEW**\nCommunity: **%s**\nCategories: **%d**\nChannels: **%d total (%d voice)**\nRoles: **%d**\nEnabled modules: **%s**\n\nDeploy creates missing roles and channels, reuses exact name matches, and activates the selected modules.", s.Configuration.CommunityName, len(s.Configuration.Categories), channels, voices, len(s.Configuration.Roles), strings.Join(features, ", "))
}
