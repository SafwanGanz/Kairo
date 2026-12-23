package setup

import "fmt"

type Category struct {
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Channels []Channel `json:"channels"`
}

type Channel struct {
	Name string `json:"name"`
	Type int    `json:"type"`
}

type Configuration struct {
	CommunityName  string          `json:"community_name"`
	Description    string          `json:"description"`
	WelcomeMessage string          `json:"welcome_message"`
	Theme          string          `json:"theme"`
	Categories     []Category      `json:"categories"`
	Roles          []string        `json:"roles"`
	Features       map[string]bool `json:"features"`
}

func DefaultConfiguration(guildName string) Configuration {
	return Configuration{
		CommunityName:  guildName,
		WelcomeMessage: "Welcome {user} to {server}! We're glad you're here. Read the rules, grab your roles and join the conversation.",
		Theme:          "Modern community",
		Categories: []Category{
			{Key: "information", Name: "✦・INFORMATION", Channels: textChannels("📜・rules", "📢・announcements", "👋・welcome", "🎭・get-roles", "📌・server-updates")},
			{Key: "hangout", Name: "☾・HANGOUT", Channels: textChannels("💬・general", "🗣・chat", "😂・memes", "🖼・media", "🌙・late-night", "🤖・bot-commands")},
			{Key: "entertainment", Name: "♬・ENTERTAINMENT", Channels: textChannels("🎵・music", "🎬・movies", "🎮・gaming", "📸・random")},
			{Key: "voice", Name: "◈・VOICE", Channels: voiceChannels("🔊・lounge", "🎧・chilling", "💤・afk")},
			{Key: "staff", Name: "♜・STAFF", Channels: textChannels("🛡・staff-chat", "📋・logs", "🚨・reports", "🔨・mod-commands")},
		},
		Roles: []string{"♛ 𝙊𝙒𝙉𝙀𝙍", "✦ 𝘼𝘿𝙈𝙄𝙉", "⚔ 𝙈𝙊𝘿", "🛡 𝙎𝙐𝙋𝙋𝙊𝙍𝙏", "꧁ 𝙑𝙄𝙋 ꧂", "💎 𝘽𝙊𝙊𝙎𝙏𝙀𝙍", "𝙈𝙀𝙈𝘽𝙀𝙍", "♡ 𝙉𝙀𝙒", "⌘ 𝘽𝙊𝙏𝙎"},
		Features: map[string]bool{
			"welcome": true, "self_roles": true, "polls": true, "suggestions": true,
			"automod": true, "security": true, "logging": true,
		},
	}
}

func textChannels(names ...string) []Channel {
	channels := make([]Channel, 0, len(names))
	for _, name := range names {
		channels = append(channels, Channel{Name: name, Type: 0})
	}
	return channels
}

func voiceChannels(names ...string) []Channel {
	channels := make([]Channel, 0, len(names))
	for _, name := range names {
		channels = append(channels, Channel{Name: name, Type: 2})
	}
	return channels
}

func (c Configuration) Validate() error {
	if len(c.CommunityName) < 1 || len(c.CommunityName) > 100 {
		return fmt.Errorf("community name must be 1 to 100 characters")
	}
	if len(c.Description) > 4000 {
		return fmt.Errorf("description must be at most 4000 characters")
	}
	if len(c.WelcomeMessage) > 2000 {
		return fmt.Errorf("welcome message must be at most 2000 characters")
	}
	if c.Theme != "Minimal" && c.Theme != "Dark aesthetic" && c.Theme != "Unicode aesthetic" && c.Theme != "Modern community" && c.Theme != "Custom" {
		return fmt.Errorf("unsupported theme")
	}
	if len(c.Categories) > 10 {
		return fmt.Errorf("at most 10 categories are allowed")
	}
	count := 0
	for _, category := range c.Categories {
		if len(category.Name) < 1 || len(category.Name) > 100 {
			return fmt.Errorf("invalid category name")
		}
		count += len(category.Channels)
		for _, channel := range category.Channels {
			if len(channel.Name) < 1 || len(channel.Name) > 100 || (channel.Type != 0 && channel.Type != 2) {
				return fmt.Errorf("invalid channel")
			}
		}
	}
	if count > 100 {
		return fmt.Errorf("at most 100 channels are allowed")
	}
	if len(c.Roles) > 25 {
		return fmt.Errorf("at most 25 roles are allowed")
	}
	return nil
}
