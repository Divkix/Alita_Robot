package models

import "time"

// CaptchaMaxRefreshes caps refreshes for member and join-request challenges.
const CaptchaMaxRefreshes = 3

// CaptchaRounds is how many correct answers a challenge requires. Each pass
// advances the attempt's stage and replaces the question.
const CaptchaRounds = 2

type CaptchaSettings struct {
	ID            uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	ChatID        int64     `gorm:"column:chat_id;uniqueIndex;not null" json:"chat_id,omitempty"`
	Enabled       bool      `gorm:"column:enabled;default:false" json:"enabled,omitempty"`
	JoinRequests  bool      `gorm:"column:join_requests;not null;default:false" json:"join_requests,omitempty"`
	CaptchaMode   string    `gorm:"column:captcha_mode;default:'math';check:chk_captcha_mode,captcha_mode IN ('math','text')" json:"captcha_mode,omitempty"`
	Timeout       int       `gorm:"column:timeout;default:2;check:chk_captcha_timeout_range,timeout BETWEEN 1 AND 10" json:"timeout,omitempty"`
	FailureAction string    `gorm:"column:failure_action;default:'kick';check:chk_captcha_failure_action,failure_action IN ('kick','ban','mute')" json:"failure_action,omitempty"`
	MaxAttempts   int       `gorm:"column:max_attempts;default:2;check:chk_captcha_max_attempts_range,max_attempts BETWEEN 1 AND 3" json:"max_attempts,omitempty"`
	CreatedAt     time.Time `gorm:"column:created_at" json:"created_at,omitempty"`
	UpdatedAt     time.Time `gorm:"column:updated_at" json:"updated_at,omitempty"`
}

func (CaptchaSettings) TableName() string {
	return "captcha_settings"
}

// DefaultCaptchaSettings is the row a chat without one reads as: captcha off,
// math mode, 2 minute timeout, kick on failure, 2 attempts, join requests
// off. Repository loaders and settings declarations consume it.
func DefaultCaptchaSettings(chatID int64) *CaptchaSettings {
	return &CaptchaSettings{
		ChatID:        chatID,
		CaptchaMode:   "math",
		Timeout:       2,
		FailureAction: "kick",
		MaxAttempts:   2,
	}
}

type CaptchaAttempts struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	UserID       int64     `gorm:"column:user_id;not null;uniqueIndex:uk_captcha_user_chat" json:"user_id,omitempty"`
	ChatID       int64     `gorm:"column:chat_id;not null;uniqueIndex:uk_captcha_user_chat;index:idx_captcha_attempts_chat_id" json:"chat_id,omitempty"`
	Answer       string    `gorm:"column:answer;not null" json:"answer,omitempty"`
	Attempts     int       `gorm:"column:attempts;default:0" json:"attempts,omitempty"`
	MessageID    int64     `gorm:"column:message_id" json:"message_id,omitempty"`
	RefreshCount int       `gorm:"column:refresh_count;default:0" json:"refresh_count,omitempty"`
	Stage        int       `gorm:"column:stage;not null;default:0" json:"stage,omitempty"`
	ExpiresAt    time.Time `gorm:"column:expires_at;not null;check:chk_captcha_expires_at,expires_at > created_at" json:"expires_at,omitempty"`
	CreatedAt    time.Time `gorm:"column:created_at" json:"created_at,omitempty"`
	UpdatedAt    time.Time `gorm:"column:updated_at" json:"updated_at,omitempty"`

	PreviousMessageID int64 `gorm:"-" json:"-"`
}

func (CaptchaAttempts) TableName() string {
	return "captcha_attempts"
}

// JoinRequestCaptcha is separate from member captchas: an applicant must never
// receive a member captcha's kick, ban or mute action, including after rollback.
type JoinRequestCaptcha struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	ChatID       int64     `gorm:"column:chat_id;not null;uniqueIndex:uk_join_request_captcha_chat_user" json:"chat_id,omitempty"`
	UserID       int64     `gorm:"column:user_id;not null;uniqueIndex:uk_join_request_captcha_chat_user" json:"user_id,omitempty"`
	UserChatID   int64     `gorm:"column:user_chat_id;not null" json:"user_chat_id,omitempty"`
	FirstName    string    `gorm:"column:first_name;not null" json:"first_name,omitempty"`
	Answer       string    `gorm:"column:answer;not null" json:"answer,omitempty"`
	Attempts     int       `gorm:"column:attempts;not null;default:0" json:"attempts,omitempty"`
	MessageID    int64     `gorm:"column:message_id;not null;default:0" json:"message_id,omitempty"`
	RefreshCount int       `gorm:"column:refresh_count;not null;default:0" json:"refresh_count,omitempty"`
	Stage        int       `gorm:"column:stage;not null;default:0" json:"stage,omitempty"`
	ExpiresAt    time.Time `gorm:"column:expires_at;not null;index:idx_join_request_captchas_expires_at;check:chk_join_request_captcha_expires_at,expires_at > created_at" json:"expires_at,omitempty"`
	CreatedAt    time.Time `gorm:"column:created_at" json:"created_at,omitempty"`
	UpdatedAt    time.Time `gorm:"column:updated_at" json:"updated_at,omitempty"`
}

func (JoinRequestCaptcha) TableName() string {
	return "join_request_captchas"
}

type StoredMessages struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	UserID      int64     `gorm:"column:user_id;not null" json:"user_id,omitempty"`
	ChatID      int64     `gorm:"column:chat_id;not null" json:"chat_id,omitempty"`
	MessageType int       `gorm:"column:message_type;not null;default:1" json:"message_type,omitempty"`
	Content     string    `gorm:"column:content;type:text" json:"content,omitempty"`
	FileID      string    `gorm:"column:file_id" json:"file_id,omitempty"`
	Caption     string    `gorm:"column:caption;type:text" json:"caption,omitempty"`
	AttemptID   uint      `gorm:"column:attempt_id;not null;index:idx_stored_attempt" json:"attempt_id,omitempty"`
	CreatedAt   time.Time `gorm:"column:created_at" json:"created_at,omitempty"`
}

func (StoredMessages) TableName() string {
	return "stored_messages"
}

type CaptchaMutedUsers struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	UserID    int64     `gorm:"column:user_id;not null;uniqueIndex:uk_captcha_muted_user_chat" json:"user_id,omitempty"`
	ChatID    int64     `gorm:"column:chat_id;not null;uniqueIndex:uk_captcha_muted_user_chat;index:idx_captcha_muted_users_chat_id" json:"chat_id,omitempty"`
	UnmuteAt  time.Time `gorm:"column:unmute_at;not null;index:idx_captcha_unmute_at" json:"unmute_at,omitempty"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at,omitempty"`
}

func (CaptchaMutedUsers) TableName() string {
	return "captcha_muted_users"
}

// CaptchaKeptRestrictions is a restriction a member already had when their
// captcha challenge began. The captcha restores it, not the chat defaults,
// when it lets the member in. Permissions is the JSON of the Bot API
// ChatPermissions; UntilDate is the restriction's Unix end, 0 for none.
type CaptchaKeptRestrictions struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	UserID      int64     `gorm:"column:user_id;not null;uniqueIndex:uk_captcha_kept_restriction_user_chat" json:"user_id,omitempty"`
	ChatID      int64     `gorm:"column:chat_id;not null;uniqueIndex:uk_captcha_kept_restriction_user_chat;index:idx_captcha_kept_restrictions_chat_id" json:"chat_id,omitempty"`
	Permissions string    `gorm:"column:permissions;not null" json:"permissions,omitempty"`
	UntilDate   int64     `gorm:"column:until_date;not null;default:0" json:"until_date,omitempty"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at,omitempty"`
}

func (CaptchaKeptRestrictions) TableName() string {
	return "captcha_kept_restrictions"
}
