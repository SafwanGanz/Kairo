package bot

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestWelcomeMessageContentRendersPlaceholders(t *testing.T) {
	got := welcomeMessageContent("Welcome {user} to {server}!", "Kairo")
	if got != "Welcome everyone to Kairo!" {
		t.Fatalf("unexpected welcome message: %q", got)
	}
}

func TestEveryoneReadPermissionsPreservesUnrelatedPermissions(t *testing.T) {
	overwrites := []*discordgo.PermissionOverwrite{
		{ID: "guild", Type: discordgo.PermissionOverwriteTypeRole, Allow: discordgo.PermissionEmbedLinks, Deny: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages},
		{ID: "staff", Type: discordgo.PermissionOverwriteTypeRole, Deny: discordgo.PermissionViewChannel},
	}

	allow, deny := everyoneReadPermissions(overwrites, "guild")

	wantAllow := int64(discordgo.PermissionEmbedLinks | discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory)
	if allow != wantAllow {
		t.Fatalf("unexpected allow permissions: got %d, want %d", allow, wantAllow)
	}
	if deny != int64(discordgo.PermissionSendMessages) {
		t.Fatalf("unexpected deny permissions: got %d, want %d", deny, discordgo.PermissionSendMessages)
	}
}

func TestPublicInformationChannelsIncludeAllMemberChannels(t *testing.T) {
	for _, name := range []string{"📜・rules", "📢・announcements", "👋・welcome", "🎭・get-roles", "📌・server-updates"} {
		if !isPublicInformationChannel(name) {
			t.Errorf("%q should be visible to everyone", name)
		}
	}
	if isPublicInformationChannel("🛡・staff-chat") {
		t.Fatal("staff channel must not be made public")
	}
}
