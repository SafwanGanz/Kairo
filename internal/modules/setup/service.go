package setup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrSessionOwned = errors.New("an active setup session belongs to another administrator")

type Session struct {
	ID              string
	GuildID         string
	AdministratorID string
	Status          string
	Configuration   Configuration
	LastError       string
}

type Service struct{ db *pgxpool.Pool }

func NewService(db *pgxpool.Pool) *Service { return &Service{db: db} }

func (s *Service) StartOrResume(ctx context.Context, guildID, administratorID, guildName string) (Session, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("begin setup session: %w", err)
	}
	defer tx.Rollback(ctx)
	var session Session
	var raw []byte
	var staleDeployment bool
	err = tx.QueryRow(ctx, `SELECT session_id,guild_id,administrator_id,status,configuration,last_error,status='deploying' AND updated_at < now() - interval '10 minutes' FROM setup_sessions WHERE guild_id=$1 AND status IN ('draft','deploying') FOR UPDATE`, guildID).Scan(&session.ID, &session.GuildID, &session.AdministratorID, &session.Status, &raw, &session.LastError, &staleDeployment)
	if err == nil {
		if session.AdministratorID != administratorID {
			return Session{}, ErrSessionOwned
		}
		if err := json.Unmarshal(raw, &session.Configuration); err != nil {
			return Session{}, fmt.Errorf("decode setup configuration: %w", err)
		}
		if session.Status == "deploying" && staleDeployment {
			_, err = tx.Exec(ctx, `UPDATE setup_sessions SET status='draft',last_error='Previous deployment was interrupted; retry to continue.',updated_at=now() WHERE session_id=$1`, session.ID)
			if err != nil {
				return Session{}, fmt.Errorf("recover interrupted setup session: %w", err)
			}
			result := `{"failures":["Previous deployment was interrupted; retry to continue."]}`
			command, err := tx.Exec(ctx, `UPDATE setup_deployments SET status='partial',result=$1::jsonb,completed_at=now() WHERE session_id=$2 AND status='running'`, result, session.ID)
			if err != nil {
				return Session{}, fmt.Errorf("record interrupted setup deployment: %w", err)
			}
			if command.RowsAffected() != 1 {
				return Session{}, errors.New("interrupted setup deployment record is missing")
			}
			if err := tx.Commit(ctx); err != nil {
				return Session{}, fmt.Errorf("commit interrupted setup recovery: %w", err)
			}
			session.Status = "draft"
			session.LastError = "Previous deployment was interrupted; retry to continue."
		}
		return session, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Session{}, fmt.Errorf("load setup session: %w", err)
	}
	var idBytes [16]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return Session{}, fmt.Errorf("generate setup session id: %w", err)
	}
	session = Session{ID: hex.EncodeToString(idBytes[:]), GuildID: guildID, AdministratorID: administratorID, Status: "draft", Configuration: DefaultConfiguration(guildName)}
	raw, err = json.Marshal(session.Configuration)
	if err != nil {
		return Session{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO setup_sessions(session_id,guild_id,administrator_id,status,configuration) VALUES ($1,$2,$3,'draft',$4::jsonb)`, session.ID, guildID, administratorID, string(raw))
	if err != nil {
		return Session{}, fmt.Errorf("create setup session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, fmt.Errorf("commit setup session: %w", err)
	}
	return session, nil
}

func (s *Service) Get(ctx context.Context, sessionID string) (Session, error) {
	var session Session
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT session_id,guild_id,administrator_id,status,configuration,last_error FROM setup_sessions WHERE session_id=$1`, sessionID).Scan(&session.ID, &session.GuildID, &session.AdministratorID, &session.Status, &raw, &session.LastError)
	if err != nil {
		return Session{}, fmt.Errorf("load setup session: %w", err)
	}
	if err := json.Unmarshal(raw, &session.Configuration); err != nil {
		return Session{}, fmt.Errorf("decode setup configuration: %w", err)
	}
	return session, nil
}

func (s *Service) Save(ctx context.Context, session Session) error {
	if err := session.Configuration.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(session.Configuration)
	if err != nil {
		return err
	}
	command, err := s.db.Exec(ctx, `UPDATE setup_sessions SET configuration=$1::jsonb,updated_at=now() WHERE session_id=$2 AND guild_id=$3 AND administrator_id=$4 AND status='draft'`, string(raw), session.ID, session.GuildID, session.AdministratorID)
	if err != nil {
		return fmt.Errorf("save setup configuration: %w", err)
	}
	if command.RowsAffected() != 1 {
		return errors.New("setup session is no longer editable")
	}
	return nil
}

func (s *Service) BeginDeploy(ctx context.Context, session Session) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	cmd, err := tx.Exec(ctx, `UPDATE setup_sessions SET status='deploying',last_error='',updated_at=now() WHERE session_id=$1 AND guild_id=$2 AND administrator_id=$3 AND status='draft'`, session.ID, session.GuildID, session.AdministratorID)
	if err != nil {
		return fmt.Errorf("lock setup deployment: %w", err)
	}
	if cmd.RowsAffected() != 1 {
		return errors.New("setup is already deploying or no longer active")
	}
	_, err = tx.Exec(ctx, `INSERT INTO setup_deployments(session_id,guild_id,status) VALUES ($1,$2,'running') ON CONFLICT(session_id) DO UPDATE SET status='running',result='{}'::jsonb,started_at=now(),completed_at=NULL`, session.ID, session.GuildID)
	if err != nil {
		return fmt.Errorf("record setup deployment: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Service) Cancel(ctx context.Context, session Session) error {
	cmd, err := s.db.Exec(ctx, `UPDATE setup_sessions SET status='cancelled',updated_at=now() WHERE session_id=$1 AND guild_id=$2 AND administrator_id=$3 AND status='draft'`, session.ID, session.GuildID, session.AdministratorID)
	if err != nil {
		return fmt.Errorf("cancel setup session: %w", err)
	}
	if cmd.RowsAffected() != 1 {
		return errors.New("setup can no longer be cancelled")
	}
	return nil
}

func (s *Service) RecordOperation(ctx context.Context, sessionID, key, kind, id string, opErr error) error {
	status, message := "completed", ""
	if opErr != nil {
		status, message = "failed", opErr.Error()
	}
	_, err := s.db.Exec(ctx, `INSERT INTO setup_operations(session_id,operation_key,resource_type,resource_id,status,error,updated_at) VALUES ($1,$2,$3,$4,$5,$6,now()) ON CONFLICT(session_id,operation_key) DO UPDATE SET resource_id=EXCLUDED.resource_id,status=EXCLUDED.status,error=EXCLUDED.error,updated_at=now()`, sessionID, key, kind, id, status, message)
	if err != nil {
		return fmt.Errorf("record setup operation %s: %w", key, err)
	}
	return nil
}

func (s *Service) GetWelcomeMessage(ctx context.Context, guildID string) (channelID, messageID string, found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT channel_id,message_id FROM guild_welcome_messages WHERE guild_id=$1`, guildID).Scan(&channelID, &messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("load welcome message: %w", err)
	}
	return channelID, messageID, true, nil
}

func (s *Service) SaveWelcomeMessage(ctx context.Context, guildID, channelID, messageID string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO guild_welcome_messages(guild_id,channel_id,message_id,updated_at) VALUES ($1,$2,$3,now()) ON CONFLICT(guild_id) DO UPDATE SET channel_id=EXCLUDED.channel_id,message_id=EXCLUDED.message_id,updated_at=now()`, guildID, channelID, messageID)
	if err != nil {
		return fmt.Errorf("save welcome message: %w", err)
	}
	return nil
}

func (s *Service) Finish(ctx context.Context, sessionID, guildID string, configuration Configuration, failures []string) error {
	status := "completed"
	if len(failures) > 0 {
		status = "partial"
	}
	result, err := json.Marshal(map[string]any{"failures": failures})
	if err != nil {
		return fmt.Errorf("encode setup deployment result: %w", err)
	}
	configurationJSON, err := json.Marshal(configuration)
	if err != nil {
		return fmt.Errorf("encode setup configuration: %w", err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if len(failures) == 0 {
		if _, err = tx.Exec(ctx, `INSERT INTO setup_configurations(guild_id,session_id,configuration,updated_at) VALUES ($1,$2,$3::jsonb,now()) ON CONFLICT(guild_id) DO UPDATE SET session_id=EXCLUDED.session_id,configuration=EXCLUDED.configuration,updated_at=now()`, guildID, sessionID, string(configurationJSON)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE guild_modules SET enabled=false,updated_at=now() WHERE guild_id=$1`, guildID); err != nil {
			return err
		}
		for module, enabled := range configuration.Features {
			if _, err = tx.Exec(ctx, `INSERT INTO guild_modules(guild_id,module_key,enabled,updated_at) VALUES ($1,$2,$3,now()) ON CONFLICT(guild_id,module_key) DO UPDATE SET enabled=EXCLUDED.enabled,updated_at=now()`, guildID, module, enabled); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE setup_deployments SET status=$1,result=$2::jsonb,completed_at=now() WHERE session_id=$3`, status, string(result), sessionID); err != nil {
		return err
	}
	sessionStatus := "deployed"
	if len(failures) > 0 {
		sessionStatus = "draft"
	}
	if _, err = tx.Exec(ctx, `UPDATE setup_sessions SET status=$1,last_error=$2,updated_at=now() WHERE session_id=$3`, sessionStatus, fmt.Sprint(failures), sessionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
