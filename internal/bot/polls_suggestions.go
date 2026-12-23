package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5"
)

func (c *Client) handleCommunityCommand(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	if i.Type != discordgo.InteractionApplicationCommand {
		return false
	}
	data := i.ApplicationCommandData()
	switch data.Name {
	case "selfrole":
		return c.handleSelfRoleCommand(s, i)
	case "poll":
		c.createPoll(s, i)
	case "poll-close":
		c.closePoll(s, i)
	case "suggest":
		c.createSuggestion(s, i)
	case "suggestion-status":
		c.setSuggestionStatus(s, i)
	case "warn", "timeout", "kick", "ban":
		c.handleModerationCommand(s, i)
	default:
		return false
	}
	return true
}

func (c *Client) handleCommunityComponent(s *discordgo.Session, i *discordgo.InteractionCreate) {
	parts := strings.Split(i.MessageComponentData().CustomID, ":")
	if c.handleSelfRoleComponent(s, i, parts) {
		return
	}
	if len(parts) == 3 && parts[0] == "pv" {
		c.votePoll(s, i, parts[1], parts[2])
		return
	}
	if len(parts) == 3 && parts[0] == "sv" {
		c.voteSuggestion(s, i, parts[1], parts[2])
	}
}

func (c *Client) createPoll(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Polls can only be created in a server.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	options, err := parsePollOptions(stringOption(i.ApplicationCommandData().Options, "options"))
	if err != nil {
		c.respond(s, i, err.Error())
		return
	}
	question := strings.TrimSpace(stringOption(i.ApplicationCommandData().Options, "question"))
	if question == "" {
		c.respond(s, i, "Poll question cannot be empty.")
		return
	}
	id, err := randomID()
	if err != nil {
		c.log.Error("generate poll ID", "error", err)
		c.respond(s, i, "Kairo could not create the poll. Please retry.")
		return
	}
	optionJSON, err := json.Marshal(options)
	if err != nil {
		c.log.Error("encode poll options", "error", err)
		c.respond(s, i, "Kairo could not encode the poll.")
		return
	}
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge poll creation", "error", err)
		return
	}
	if !c.requireModuleDeferred(s, ctx, i, "polls") {
		return
	}
	_, err = c.db.Exec(ctx, `INSERT INTO community_polls(poll_id,guild_id,channel_id,creator_id,question,options) VALUES ($1,$2,$3,$4,$5,$6::jsonb)`, id, i.GuildID, i.ChannelID, i.Member.User.ID, question, string(optionJSON))
	if err != nil {
		c.log.Error("store poll", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not save this poll.")
		return
	}
	message, err := s.ChannelMessageSendComplex(i.ChannelID, pollMessage(id, question, options, make([]int, len(options)), false))
	if err != nil {
		_, updateErr := c.db.Exec(ctx, `UPDATE community_polls SET status='failed',closed_at=now() WHERE poll_id=$1`, id)
		if updateErr != nil {
			c.log.Error("mark unsent poll as failed", "poll_id", id, "error", updateErr)
		}
		c.log.Error("send poll message", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not post the poll. Check Kairo's channel permissions.")
		return
	}
	if _, err := c.db.Exec(ctx, `UPDATE community_polls SET message_id=$1 WHERE poll_id=$2`, message.ID, id); err != nil {
		c.log.Error("save poll message ID", "poll_id", id, "error", err)
		c.editDeferred(s, i, "The poll was posted, but Kairo could not save its message reference. Votes may not update the poll display.")
		return
	}
	c.editDeferred(s, i, "Poll posted. Poll ID: `"+id+"`")
}

func parsePollOptions(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{"Yes", "No"}, nil
	}
	parts := strings.Split(raw, "|")
	if len(parts) < 2 || len(parts) > 5 {
		return nil, fmt.Errorf("Provide between 2 and 5 choices, separated by `|`.")
	}
	options := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		option := strings.TrimSpace(part)
		if option == "" || utf8.RuneCountInString(option) > 80 {
			return nil, fmt.Errorf("Each poll choice must contain 1 to 80 characters.")
		}
		key := strings.ToLower(option)
		if seen[key] {
			return nil, fmt.Errorf("Poll choices must be unique.")
		}
		seen[key] = true
		options = append(options, option)
	}
	return options, nil
}

func pollMessage(id, question string, options []string, votes []int, closed bool) *discordgo.MessageSend {
	components := make([]discordgo.MessageComponent, 0, len(options))
	for index, option := range options {
		count := 0
		if index < len(votes) {
			count = votes[index]
		}
		components = append(components, discordgo.Button{
			CustomID: "pv:" + id + ":" + strconv.Itoa(index),
			Label:    fmt.Sprintf("%s · %d", option, count),
			Style:    discordgo.PrimaryButton,
			Disabled: closed,
		})
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title:       "📊 Community poll",
			Description: question,
			Color:       0x5865F2,
			Footer:      &discordgo.MessageEmbedFooter{Text: "Poll ID: " + id},
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: components}},
		AllowedMentions: &discordgo.MessageAllowedMentions{
			Parse: []discordgo.AllowedMentionType{},
		},
	}
}

func (c *Client) votePoll(s *discordgo.Session, i *discordgo.InteractionCreate, pollID, rawIndex string) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Poll votes are only accepted in a server.")
		return
	}
	index, err := strconv.Atoi(rawIndex)
	if err != nil {
		c.respond(s, i, "That poll choice is invalid.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge poll vote", "error", err)
		return
	}
	if !c.requireModuleDeferred(s, ctx, i, "polls") {
		return
	}
	var guildID, channelID, messageID, question, status string
	var optionJSON []byte
	err = c.db.QueryRow(ctx, `SELECT guild_id,channel_id,message_id,question,options,status FROM community_polls WHERE poll_id=$1`, pollID).Scan(&guildID, &channelID, &messageID, &question, &optionJSON, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && guildID != i.GuildID) {
		c.editDeferred(s, i, "That poll is unavailable in this server.")
		return
	}
	if err != nil {
		c.log.Error("load poll for vote", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not load this poll.")
		return
	}
	if channelID != i.ChannelID {
		c.editDeferred(s, i, "This poll button is not attached to its original poll message.")
		return
	}
	var options []string
	if err := json.Unmarshal(optionJSON, &options); err != nil {
		c.log.Error("decode poll choices", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "This poll's choices could not be read.")
		return
	}
	if status != "open" || index < 0 || index >= len(options) {
		c.editDeferred(s, i, "This poll is closed or the selected choice is invalid.")
		return
	}
	tx, err := c.db.Begin(ctx)
	if err != nil {
		c.editDeferred(s, i, "Could not record your vote.")
		return
	}
	defer tx.Rollback(ctx)
	var lockedStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM community_polls WHERE poll_id=$1 AND guild_id=$2 FOR UPDATE`, pollID, i.GuildID).Scan(&lockedStatus); err != nil {
		c.log.Error("lock poll for vote", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not confirm that this poll is open.")
		return
	}
	if lockedStatus != "open" {
		c.editDeferred(s, i, "This poll has closed.")
		return
	}
	_, err = tx.Exec(ctx, `INSERT INTO community_poll_votes(poll_id,user_id,option_index) VALUES ($1,$2,$3) ON CONFLICT(poll_id,user_id) DO UPDATE SET option_index=EXCLUDED.option_index,updated_at=now()`, pollID, i.Member.User.ID, index)
	if err != nil {
		c.log.Error("save poll vote", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not save your vote.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.log.Error("commit poll vote", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not save your vote.")
		return
	}
	c.editDeferred(s, i, "Your vote for **"+options[index]+"** was recorded. You can change it by choosing another option.")
	if err := c.refreshPollMessage(ctx, s, pollID, channelID, messageID, question, options, false); err != nil {
		c.log.Error("refresh poll message", "poll_id", pollID, "error", err)
	}
}

func (c *Client) refreshPollMessage(ctx context.Context, s *discordgo.Session, id, channelID, messageID, question string, options []string, closed bool) error {
	rows, err := c.db.Query(ctx, `SELECT option_index,count(*) FROM community_poll_votes WHERE poll_id=$1 GROUP BY option_index`, id)
	if err != nil {
		return fmt.Errorf("load poll totals: %w", err)
	}
	votes := make([]int, len(options))
	for rows.Next() {
		var index, count int
		if err := rows.Scan(&index, &count); err != nil {
			rows.Close()
			return fmt.Errorf("read poll totals: %w", err)
		}
		if index >= 0 && index < len(votes) {
			votes[index] = count
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read poll totals: %w", err)
	}
	rows.Close()

	message := pollMessage(id, question, options, votes, closed)
	edit := discordgo.NewMessageEdit(channelID, messageID)
	edit.Embeds = &message.Embeds
	edit.Components = &message.Components
	edit.AllowedMentions = message.AllowedMentions
	if _, err := s.ChannelMessageEditComplex(edit); err != nil {
		return fmt.Errorf("edit poll message: %w", err)
	}
	return nil
}

func (c *Client) closePoll(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Polls can only be closed in a server.")
		return
	}
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge poll close", "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if !c.requireModuleDeferred(s, ctx, i, "polls") {
		return
	}
	pollID := stringOption(i.ApplicationCommandData().Options, "poll_id")
	var guildID, creatorID, channelID, messageID, question, status string
	var optionJSON []byte
	err := c.db.QueryRow(ctx, `SELECT guild_id,creator_id,channel_id,message_id,question,options,status FROM community_polls WHERE poll_id=$1`, pollID).Scan(&guildID, &creatorID, &channelID, &messageID, &question, &optionJSON, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && guildID != i.GuildID) {
		c.editDeferred(s, i, "Poll not found.")
		return
	}
	if err != nil {
		c.log.Error("load poll to close", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not load this poll.")
		return
	}
	if creatorID != i.Member.User.ID && !hasPermission(i.Member.Permissions, discordgo.PermissionManageMessages) && !hasPermission(i.Member.Permissions, discordgo.PermissionAdministrator) {
		c.editDeferred(s, i, "Only the poll creator or a moderator with Manage Messages can close this poll.")
		return
	}
	if status != "open" {
		c.editDeferred(s, i, "This poll is already closed.")
		return
	}
	command, err := c.db.Exec(ctx, `UPDATE community_polls SET status='closed',closed_at=now() WHERE poll_id=$1 AND guild_id=$2 AND status='open'`, pollID, i.GuildID)
	if err != nil {
		c.log.Error("close poll", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Could not close the poll.")
		return
	}
	if command.RowsAffected() == 0 {
		c.editDeferred(s, i, "This poll was already closed.")
		return
	}
	var options []string
	if err := json.Unmarshal(optionJSON, &options); err != nil {
		c.log.Error("decode poll choices", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Poll closed, but its results could not be displayed.")
		return
	}
	if err := c.refreshPollMessage(ctx, s, pollID, channelID, messageID, question, options, true); err != nil {
		c.log.Error("refresh closed poll", "poll_id", pollID, "error", err)
		c.editDeferred(s, i, "Poll closed, but Kairo could not update its message.")
		return
	}
	c.editDeferred(s, i, "Poll closed.")
}

func (c *Client) createSuggestion(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Suggestions can only be submitted in a server.")
		return
	}
	text := strings.TrimSpace(stringOption(i.ApplicationCommandData().Options, "idea"))
	if utf8.RuneCountInString(text) < 5 || utf8.RuneCountInString(text) > 1500 {
		c.respond(s, i, "Suggestion must contain 5 to 1500 characters.")
		return
	}
	id, err := randomID()
	if err != nil {
		c.log.Error("generate suggestion ID", "error", err)
		c.respond(s, i, "Kairo could not create the suggestion. Please retry.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge suggestion", "error", err)
		return
	}
	if !c.requireModuleDeferred(s, ctx, i, "suggestions") {
		return
	}
	_, err = c.db.Exec(ctx, `INSERT INTO community_suggestions(suggestion_id,guild_id,channel_id,author_id,suggestion) VALUES ($1,$2,$3,$4,$5)`, id, i.GuildID, i.ChannelID, i.Member.User.ID, text)
	if err != nil {
		c.log.Error("store suggestion", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not save your suggestion.")
		return
	}
	message, err := s.ChannelMessageSendComplex(i.ChannelID, suggestionMessage(id, text, 0, 0, "open"))
	if err != nil {
		if _, deleteErr := c.db.Exec(ctx, `DELETE FROM community_suggestions WHERE suggestion_id=$1`, id); deleteErr != nil {
			c.log.Error("remove unposted suggestion", "suggestion_id", id, "error", deleteErr)
		}
		c.log.Error("post suggestion", "guild_id", i.GuildID, "error", err)
		c.editDeferred(s, i, "Could not post the suggestion. Check Kairo's channel permissions.")
		return
	}
	if _, err := c.db.Exec(ctx, `UPDATE community_suggestions SET message_id=$1 WHERE suggestion_id=$2`, message.ID, id); err != nil {
		c.log.Error("save suggestion message ID", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Your suggestion was posted, but Kairo could not save its message reference.")
		return
	}
	c.editDeferred(s, i, "Suggestion posted for community feedback. ID: `"+id+"`")
}

func suggestionMessage(id, text string, upvotes, downvotes int, status string) *discordgo.MessageSend {
	color := 0x5865F2
	if status == "accepted" {
		color = 0x57F287
	} else if status == "declined" {
		color = 0xED4245
	}
	title := "💡 Community suggestion"
	if status != "open" {
		title += " · " + strings.ToUpper(status)
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title:       title,
			Description: text,
			Color:       color,
			Footer:      &discordgo.MessageEmbedFooter{Text: "Suggestion ID: " + id},
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{CustomID: "sv:" + id + ":1", Label: fmt.Sprintf("👍 %d", upvotes), Style: discordgo.SuccessButton, Disabled: status != "open"},
			discordgo.Button{CustomID: "sv:" + id + ":-1", Label: fmt.Sprintf("👎 %d", downvotes), Style: discordgo.DangerButton, Disabled: status != "open"},
		}}},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}
}

func (c *Client) voteSuggestion(s *discordgo.Session, i *discordgo.InteractionCreate, id, rawVote string) {
	if i.GuildID == "" || i.Member == nil || i.Member.User == nil {
		c.respond(s, i, "Suggestion votes are only accepted in a server.")
		return
	}
	vote, err := strconv.Atoi(rawVote)
	if err != nil || (vote != -1 && vote != 1) {
		c.respond(s, i, "That suggestion vote is invalid.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge suggestion vote", "error", err)
		return
	}
	if !c.requireModuleDeferred(s, ctx, i, "suggestions") {
		return
	}
	var guildID, channelID, messageID, text, status string
	err = c.db.QueryRow(ctx, `SELECT guild_id,channel_id,message_id,suggestion,status FROM community_suggestions WHERE suggestion_id=$1`, id).Scan(&guildID, &channelID, &messageID, &text, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && guildID != i.GuildID) {
		c.editDeferred(s, i, "Suggestion not found.")
		return
	}
	if err != nil {
		c.log.Error("load suggestion vote", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not load this suggestion.")
		return
	}
	if channelID != i.ChannelID {
		c.editDeferred(s, i, "This vote button is not attached to its original suggestion.")
		return
	}
	if status != "open" {
		c.editDeferred(s, i, "Voting on this suggestion is closed.")
		return
	}
	tx, err := c.db.Begin(ctx)
	if err != nil {
		c.log.Error("begin suggestion vote", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not save your vote.")
		return
	}
	defer tx.Rollback(ctx)
	var lockedStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM community_suggestions WHERE suggestion_id=$1 AND guild_id=$2 FOR UPDATE`, id, i.GuildID).Scan(&lockedStatus); err != nil {
		c.log.Error("lock suggestion for vote", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not confirm that voting is open.")
		return
	}
	if lockedStatus != "open" {
		c.editDeferred(s, i, "Voting on this suggestion is closed.")
		return
	}
	_, err = tx.Exec(ctx, `INSERT INTO community_suggestion_votes(suggestion_id,user_id,vote) VALUES ($1,$2,$3) ON CONFLICT(suggestion_id,user_id) DO UPDATE SET vote=EXCLUDED.vote,updated_at=now()`, id, i.Member.User.ID, vote)
	if err != nil {
		c.log.Error("save suggestion vote", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not save your vote.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.log.Error("commit suggestion vote", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not save your vote.")
		return
	}
	c.editDeferred(s, i, "Your vote was recorded. You can change it by selecting the other button.")
	if err := c.refreshSuggestionMessage(ctx, s, id, channelID, messageID, text, status); err != nil {
		c.log.Error("refresh suggestion vote totals", "suggestion_id", id, "error", err)
	}
}

func (c *Client) refreshSuggestionMessage(ctx context.Context, s *discordgo.Session, id, channelID, messageID, text, status string) error {
	var upvotes, downvotes int
	if err := c.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE vote=1),count(*) FILTER (WHERE vote=-1) FROM community_suggestion_votes WHERE suggestion_id=$1`, id).Scan(&upvotes, &downvotes); err != nil {
		return fmt.Errorf("load suggestion vote totals: %w", err)
	}
	message := suggestionMessage(id, text, upvotes, downvotes, status)
	edit := discordgo.NewMessageEdit(channelID, messageID)
	edit.Embeds = &message.Embeds
	edit.Components = &message.Components
	edit.AllowedMentions = message.AllowedMentions
	if _, err := s.ChannelMessageEditComplex(edit); err != nil {
		return fmt.Errorf("edit suggestion post: %w", err)
	}
	return nil
}

func (c *Client) setSuggestionStatus(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil || !hasPermission(i.Member.Permissions, discordgo.PermissionManageMessages) {
		c.respond(s, i, "Manage Messages permission is required in a server.")
		return
	}
	if err := c.deferEphemeral(s, i); err != nil {
		c.log.Error("acknowledge suggestion status", "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if !c.requireModuleDeferred(s, ctx, i, "suggestions") {
		return
	}
	id := stringOption(i.ApplicationCommandData().Options, "suggestion_id")
	status := stringOption(i.ApplicationCommandData().Options, "status")
	if status != "accepted" && status != "declined" {
		c.editDeferred(s, i, "Choose accepted or declined.")
		return
	}
	var guildID, channelID, messageID, text string
	err := c.db.QueryRow(ctx, `UPDATE community_suggestions SET status=$1,updated_at=now() WHERE suggestion_id=$2 AND guild_id=$3 AND status='open' RETURNING guild_id,channel_id,message_id,suggestion`, status, id, i.GuildID).Scan(&guildID, &channelID, &messageID, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		c.editDeferred(s, i, "Suggestion not found or already resolved.")
		return
	}
	if err != nil {
		c.log.Error("resolve suggestion", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Could not update the suggestion status.")
		return
	}
	if err := c.refreshSuggestionMessage(ctx, s, id, channelID, messageID, text, status); err != nil {
		c.log.Error("refresh resolved suggestion", "suggestion_id", id, "error", err)
		c.editDeferred(s, i, "Status saved, but Kairo could not update the suggestion post.")
		return
	}
	c.editDeferred(s, i, "Suggestion marked **"+status+"**.")
}
