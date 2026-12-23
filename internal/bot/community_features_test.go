package bot

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestParsePollOptions(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{name: "default choices", input: "", want: []string{"Yes", "No"}},
		{name: "trimmed choices", input: " Cats | Dogs ", want: []string{"Cats", "Dogs"}},
		{name: "too few", input: "Only one", wantErr: true},
		{name: "duplicate choices", input: "Yes | yes", wantErr: true},
		{name: "too many", input: "A|B|C|D|E|F", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parsePollOptions(test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("parsePollOptions() error = %v, wantErr %v", err, test.wantErr)
			}
			if !test.wantErr && len(got) != len(test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
			for index := range got {
				if got[index] != test.want[index] {
					t.Fatalf("got %v, want %v", got, test.want)
				}
			}
		})
	}
}

func TestSafeSelfRoleRejectsElevatedPermissions(t *testing.T) {
	if !safeSelfRolePermissions(&discordgo.Role{Permissions: discordgo.PermissionUseExternalEmojis}) {
		t.Fatal("ordinary community permissions should be allowed")
	}
	for _, permission := range []int64{
		discordgo.PermissionAdministrator,
		discordgo.PermissionManageRoles,
		discordgo.PermissionBanMembers,
		discordgo.PermissionMentionEveryone,
	} {
		if safeSelfRolePermissions(&discordgo.Role{Permissions: permission}) {
			t.Errorf("permission %d should not be self-assignable", permission)
		}
	}
}

func TestCanBotManageSelfRoleChecksHierarchyAndManagedRoles(t *testing.T) {
	roles := []*discordgo.Role{
		{ID: "below", Position: 2},
		{ID: "bot", Position: 3},
		{ID: "equal", Position: 3},
		{ID: "managed", Position: 1, Managed: true},
	}
	bot := &discordgo.Member{Roles: []string{"bot"}}
	if !canBotManageSelfRole(roles[0], roles, bot) {
		t.Fatal("bot should be able to manage a safe role below its highest role")
	}
	for _, role := range []*discordgo.Role{roles[1], roles[2], roles[3]} {
		if canBotManageSelfRole(role, roles, bot) {
			t.Errorf("bot should not be able to manage role %q", role.ID)
		}
	}
}

func TestMessageRateLimitOnlyTriggersOnSixthMessage(t *testing.T) {
	client := &Client{messageRates: make(map[string][]time.Time)}
	start := time.Now()
	for index := 0; index < 5; index++ {
		if client.recordMessageAndShouldDelete("guild", "user", start.Add(time.Duration(index)*time.Second)) {
			t.Fatalf("triggered before the sixth message at %d", index+1)
		}
	}
	if !client.recordMessageAndShouldDelete("guild", "user", start.Add(5*time.Second)) {
		t.Fatal("expected the sixth message to trigger the rate limit")
	}
}
