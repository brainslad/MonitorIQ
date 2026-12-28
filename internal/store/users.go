// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Authentication sources.
const (
	SourceLocal = "local"
	SourceLDAP  = "ldap"
	SourceOIDC  = "oidc"
)

// Session MFA states.
const (
	MFADone   = ""
	MFAVerify = "verify"
	MFAEnroll = "enroll"
)

// ErrUsernameTaken is returned when an external identity would reuse the
// username of a different account.
var ErrUsernameTaken = errors.New("a user with that name already exists")

type User struct {
	ID          int64
	Username    string
	CreatedAt   time.Time
	LastLoginAt *time.Time
	Source      string
	ExternalID  string
	DisplayName string
	Email       string
	TOTPEnabled bool
	EmailAlerts bool
	// CustomName is set when the display name was chosen in MonitorIQ.
	CustomName bool
	Role       string // RoleAdmin or RoleViewer
}

// User roles.
const (
	// RoleAdmin manages everything: monitors, hosts, groups, status pages,
	// users and settings.
	RoleAdmin = "admin"
	// RoleViewer only looks: the dashboard, monitors, reports and exports,
	// and manages their own account.
	RoleViewer = "viewer"
)

// IsAdmin reports whether the user may change the configuration.
func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleAdmin }

// RoleLabel is the role as shown in the interface.
func (u *User) RoleLabel() string {
	if u.IsAdmin() {
		return "Administrator"
	}
	return "Read-only"
}

// CleanRole checks a role from a form ("" is a viewer).
func CleanRole(role string) (string, error) {
	switch role {
	case RoleAdmin, RoleViewer:
		return role, nil
	case "":
		return RoleViewer, nil
	}
	return "", errors.New("invalid role")
}

// IsLocal reports whether the user signs in with a password stored here.
func (u *User) IsLocal() bool { return u.Source == SourceLocal }

// Greeting is the name the dashboard greets the user with: the display name
// chosen in MonitorIQ as typed, else the first word of the directory name
// or of the username ("jane.doe" → "Jane").
func (u *User) Greeting() string {
	if u.CustomName && strings.TrimSpace(u.DisplayName) != "" {
		return strings.TrimSpace(u.DisplayName)
	}
	name := strings.TrimSpace(u.DisplayName)
	if name == "" {
		name = strings.TrimSpace(u.Username)
	}
	if i := strings.IndexAny(name, " @._-"); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return ""
	}
	r := []rune(name)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// Label is the display name, falling back to the username.
func (u *User) Label() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

const userCols = `u.id, u.username, u.created_at, u.last_login_at, u.auth_source, u.external_id, u.display_name, u.email, u.totp_enabled, u.email_alerts, u.display_name_custom, u.role`

func scanUser(r pgx.Row, extra ...any) (*User, error) {
	var u User
	dest := append([]any{&u.ID, &u.Username, &u.CreatedAt, &u.LastLoginAt, &u.Source, &u.ExternalID,
		&u.DisplayName, &u.Email, &u.TOTPEnabled, &u.EmailAlerts, &u.CustomName, &u.Role}, extra...)
	if err := r.Scan(dest...); err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func hashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", errors.New("the password must be at least 8 characters long")
	}
	if len(pw) > 72 {
		return "", errors.New("the password can be at most 72 bytes long")
	}
	if weakPassword(pw) {
		return "", errors.New("this password is too easy to guess: avoid common passwords, repeated characters and runs such as 12345678 or abcdefgh")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), 12)
	return string(h), err
}

// commonPasswords are passwords of 8 or more characters that sit at the top
// of every leaked-password list: guessing them takes only a few attempts.
var commonPasswords = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`password password1 password12 password123 passw0rd p@ssw0rd p@ssword
		iloveyou sunshine princess football baseball welcome welcome1 welcome123 monkey123 dragon123
		qwertyuiop qwerty123 qwerty12 1q2w3e4r 1q2w3e4r5t q1w2e3r4 qazwsxedc zaq12wsx asdfghjkl asdfgh123
		letmein1 trustno1 superman batman123 master123 shadow123 michael1 jennifer charlie1
		admin123 admin1234 admin12345 administrator root1234 changeme changeme1 default1 secret123
		monitoriq monitoriq1 uptime123 computer internet whatever starwars liverpool chelsea1 benfica1
		portugal portugal1 lisboa123 sporting1 abcd1234 abc12345 aa123456 a1234567 1234qwer 123qwe123
		11111111 00000000 88888888 12341234 11223344 123123123 1234abcd 987654321 147258369 123654789`) {
		commonPasswords[p] = true
	}
}

// weakPassword reports whether pw is a common password, one character
// repeated, or a plain run of digits or letters (12345678, abcdefgh, 87654321).
func weakPassword(pw string) bool {
	l := strings.ToLower(pw)
	if commonPasswords[l] {
		return true
	}
	same, up, down := true, true, true
	for i := 1; i < len(l); i++ {
		d := int(l[i]) - int(l[i-1])
		same = same && d == 0
		up = up && d == 1
		down = down && d == -1
	}
	return same || up || down
}

func uniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "users_username_key") {
		return ErrUsernameTaken
	}
	return err
}

// CreateUser creates a local administrator with a password.
func (s *Store) CreateUser(ctx context.Context, username, password string) (int64, error) {
	return s.CreateUserNamed(ctx, username, "", password, RoleAdmin)
}

// CreateUserNamed creates a local user with a password, a display name and
// a role ("" is a viewer).
func (s *Store) CreateUserNamed(ctx context.Context, username, displayName, password, role string) (int64, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0, errors.New("username is required")
	}
	role, err := CleanRole(role)
	if err != nil {
		return 0, err
	}
	h, err := hashPassword(password)
	if err != nil {
		return 0, err
	}
	displayName, err = CleanDisplayName(displayName)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.Pool.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name, display_name_custom, role)
		VALUES ($1,$2,$3,$3 <> '',$4) RETURNING id`, username, h, displayName, role).Scan(&id)
	return id, uniqueErr(err)
}

// CreateExternalUser pre-registers (externalID empty) or provisions a user
// that signs in through LDAP or OpenID Connect. Accounts created at the
// first sign-in get role "" and so are viewers.
func (s *Store) CreateExternalUser(ctx context.Context, source, username, externalID, displayName, email, role string) (*User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, errors.New("username is required")
	}
	role, err := CleanRole(role)
	if err != nil {
		return nil, err
	}
	if source != SourceLDAP && source != SourceOIDC {
		return nil, errors.New("invalid authentication source")
	}
	u, err := scanUser(s.Pool.QueryRow(ctx, `INSERT INTO users AS u (username, password_hash, auth_source, external_id, display_name, email, role)
		VALUES ($1,'',$2,$3,$4,$5,$6) RETURNING `+userCols, username, source, externalID, displayName, email, role))
	return u, uniqueErr(err)
}

// FindExternalUser resolves an external identity to a user. It matches the
// stable external id first and then a pre-registered user (same source and
// username, no external id yet), which it links to the identity.
//
// Without link, accounts that were never signed in to are not matched by name.
func (s *Store) FindExternalUser(ctx context.Context, source, externalID, username string, link bool) (*User, error) {
	u, err := scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE auth_source=$1 AND external_id=$2`, source, externalID))
	if err == nil || !errors.Is(err, ErrNotFound) {
		return u, err
	}
	if !link {
		return nil, ErrNotFound
	}
	return scanUser(s.Pool.QueryRow(ctx, `UPDATE users u SET external_id=$3
		WHERE auth_source=$1 AND lower(username)=lower($2) AND external_id='' RETURNING `+userCols, source, username, externalID))
}

// UpdateProfile refreshes the name and e-mail reported by the directory.
// A display name set in MonitorIQ (SetDisplayName) is kept.
func (s *Store) UpdateProfile(ctx context.Context, id int64, displayName, email string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE users SET display_name = CASE WHEN display_name_custom THEN display_name ELSE $2 END,
		email=$3 WHERE id=$1`, id, displayName, email)
	return err
}

// MaxDisplayName is the longest display name accepted, in characters.
const MaxDisplayName = 80

// CleanDisplayName trims a display name and checks its length and characters.
func CleanDisplayName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > MaxDisplayName {
		return "", errors.New("the display name can be at most 80 characters long")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("the display name contains invalid characters")
		}
	}
	return name, nil
}

// SetDisplayName sets the name shown in the interface and the dashboard
// greeting. An empty name goes back to the username (or, for LDAP and SSO
// users, to the name the directory reports at the next sign-in).
func (s *Store) SetDisplayName(ctx context.Context, id int64, name string) error {
	name, err := CleanDisplayName(name)
	if err != nil {
		return err
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE users SET display_name=$2, display_name_custom=($2 <> '') WHERE id=$1`, id, name)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// HeatMonitors returns the monitors a user pinned to the availability map.
func (s *Store) HeatMonitors(ctx context.Context, id int64) ([]int64, error) {
	var ids []int64
	err := s.Pool.QueryRow(ctx, `SELECT heat_monitors FROM users WHERE id=$1`, id).Scan(&ids)
	return ids, notFound(err)
}

// MaxHeatMonitors is the number of rows of the dashboard availability map.
const MaxHeatMonitors = 10

// SetHeatMonitors pins up to MaxHeatMonitors monitors, in order, to a user's
// availability map. Unknown ids and duplicates are dropped.
func (s *Store) SetHeatMonitors(ctx context.Context, id int64, monitors []int64) error {
	seen := map[int64]bool{}
	var keep []int64
	for _, m := range monitors {
		if m > 0 && !seen[m] {
			seen[m] = true
			keep = append(keep, m)
		}
	}
	if keep == nil {
		keep = []int64{}
	}
	// Keep the order given, drop monitors that do not exist, then cap.
	_, err := s.Pool.Exec(ctx, `UPDATE users SET heat_monitors = coalesce((
		SELECT array_agg(x.id ORDER BY x.n) FROM (
			SELECT p.id, p.n FROM unnest($2::bigint[]) WITH ORDINALITY AS p(id, n)
			JOIN monitors m ON m.id = p.id ORDER BY p.n LIMIT $3) x), '{}') WHERE id=$1`, id, keep, MaxHeatMonitors)
	return err
}

func (s *Store) GetUser(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE id=$1`, id))
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE lower(username)=lower($1)
		ORDER BY (username=$1) DESC LIMIT 1`, strings.TrimSpace(username)))
}

// SetPasswordByUsername sets (or creates) a local user with the given
// password. It is the command-line way in, so a new user is an administrator.
func (s *Store) SetPasswordByUsername(ctx context.Context, username, password string) error {
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	tag, err := s.Pool.Exec(ctx, `INSERT INTO users (username, password_hash, role) VALUES ($1,$2,'admin')
		ON CONFLICT (username) DO UPDATE SET password_hash = EXCLUDED.password_hash WHERE users.auth_source='local'`, username, h)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("this user signs in through LDAP or SSO; its password is managed there")
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username=$1)`, username)
	return err
}

func (s *Store) SetPassword(ctx context.Context, id int64, password string) error {
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1 AND auth_source='local'`, id, h)
	return err
}

// Authenticate checks local credentials and returns the user on success.
func (s *Store) Authenticate(ctx context.Context, username, password string) (*User, error) {
	var hash string
	u, err := scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+`, u.password_hash FROM users u
		WHERE username=$1 AND auth_source='local'`, strings.TrimSpace(username)), &hash)
	if err != nil {
		// Spend comparable time to avoid user enumeration by timing.
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrNotFound
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, ErrNotFound
	}
	return u, nil
}

// TouchLogin records a successful sign-in.
func (s *Store) TouchLogin(ctx context.Context, id int64) {
	_, _ = s.Pool.Exec(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, id)
}

func (s *Store) CheckPassword(ctx context.Context, id int64, password string) bool {
	var hash string
	if err := s.Pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 AND auth_source='local'`, id).Scan(&hash); err != nil || hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+userCols+` FROM users u ORDER BY username`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
		u, err := scanUser(r)
		if err != nil {
			return User{}, err
		}
		return *u, nil
	})
}

// errLastAdmin keeps at least one administrator, so the configuration can
// always be changed from the interface.
var errLastAdmin = errors.New("the last administrator cannot be removed or made read-only")

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n <= 1 {
		return errors.New("the last user cannot be deleted")
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM users WHERE id=$1 AND (role <> 'admin'
		OR (SELECT count(*) FROM users WHERE role='admin') > 1)`, id)
	if err == nil && tag.RowsAffected() == 0 {
		if _, gerr := s.GetUser(ctx, id); gerr != nil {
			return gerr
		}
		return errLastAdmin
	}
	return err
}

// SetRole changes a user's role. The last administrator stays one. The
// user's sessions end, so the new rights apply at once.
func (s *Store) SetRole(ctx context.Context, id int64, role string) error {
	if role != RoleAdmin && role != RoleViewer {
		return errors.New("invalid role")
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE users SET role=$2 WHERE id=$1 AND role <> $2
		AND ($2 = 'admin' OR (SELECT count(*) FROM users WHERE role='admin') > 1)`, id, role)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		u, err := s.GetUser(ctx, id)
		if err != nil {
			return err
		}
		if u.Role == role {
			return nil
		}
		return errLastAdmin
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id)
	return err
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------- two-factor

// TOTPSecret returns the stored (encrypted) TOTP secret and the last
// accepted time step.
func (s *Store) TOTPSecret(ctx context.Context, id int64) (secret string, lastStep int64, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT totp_secret, totp_last_step FROM users WHERE id=$1 AND totp_enabled`, id).Scan(&secret, &lastStep)
	return secret, lastStep, notFound(err)
}

// UseTOTPStep records step as used. It fails when the step (or a later one)
// was already used, which prevents a code from being replayed.
func (s *Store) UseTOTPStep(ctx context.Context, id, step int64) bool {
	tag, err := s.Pool.Exec(ctx, `UPDATE users SET totp_last_step=$2 WHERE id=$1 AND totp_last_step < $2`, id, step)
	return err == nil && tag.RowsAffected() == 1
}

// ErrTOTPEnabled is returned by EnableTOTP when the user already has 2FA.
var ErrTOTPEnabled = errors.New("two-factor authentication is already on")

// EnableTOTP stores the encrypted secret, enables 2FA and replaces the
// recovery codes. It never replaces the 2FA of a user who already has it.
func (s *Store) EnableTOTP(ctx context.Context, id int64, encSecret string, step int64, recovery []string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE users SET totp_secret=$2, totp_enabled=true, totp_last_step=$3 WHERE id=$1 AND NOT totp_enabled`, id, encSecret, step)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrTOTPEnabled
	}
	if err := replaceRecovery(ctx, tx, id, recovery); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DisableTOTP turns 2FA off and deletes the recovery codes.
func (s *Store) DisableTOTP(ctx context.Context, id int64) error {
	_, err := s.Pool.Exec(ctx, `WITH d AS (DELETE FROM recovery_codes WHERE user_id=$1)
		UPDATE users SET totp_secret='', totp_enabled=false, totp_last_step=0 WHERE id=$1`, id)
	return err
}

// ResetTOTP is used by administrators: it disables 2FA and signs the user out.
func (s *Store) ResetTOTP(ctx context.Context, id int64) error {
	if err := s.DisableTOTP(ctx, id); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id)
	return err
}

func (s *Store) ReplaceRecoveryCodes(ctx context.Context, id int64, codes []string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := replaceRecovery(ctx, tx, id, codes); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func normalizeCode(c string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}

func codeHash(c string) []byte {
	h := sha256.Sum256([]byte("monitoriq-recovery:" + normalizeCode(c)))
	return h[:]
}

func replaceRecovery(ctx context.Context, tx pgx.Tx, id int64, codes []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id=$1`, id); err != nil {
		return err
	}
	for _, c := range codes {
		if _, err := tx.Exec(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES ($1,$2)`, id, codeHash(c)); err != nil {
			return err
		}
	}
	return nil
}

// UseRecoveryCode consumes a recovery code. It returns false when the code
// is unknown or was already used.
func (s *Store) UseRecoveryCode(ctx context.Context, id int64, code string) bool {
	if len(normalizeCode(code)) < 8 {
		return false
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`,
		id, codeHash(code))
	return err == nil && tag.RowsAffected() == 1
}

// RecoveryCodesLeft counts unused recovery codes.
func (s *Store) RecoveryCodesLeft(ctx context.Context, id int64) int {
	var n int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id=$1 AND used_at IS NULL`, id).Scan(&n)
	return n
}

// ---------------------------------------------------------------- sessions

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Session is an authenticated (or partially authenticated) browser session.
type Session struct {
	User   *User
	CSRF   string
	MFA    string // MFADone, MFAVerify or MFAEnroll
	Method string // how the first factor was verified: local, ldap, oidc
}

// CreateSession creates a login session and returns its token.
func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration, mfa, method string) (string, error) {
	token := randomToken(32)
	_, err := s.Pool.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at, mfa, method) VALUES ($1,$2,$3,$4,$5,$6)`,
		tokenHash(token), userID, randomToken(24), time.Now().Add(ttl), mfa, method)
	return token, err
}

// GetSession resolves a session token.
func (s *Store) GetSession(ctx context.Context, token string) (*Session, error) {
	var sess Session
	u, err := scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+`, s.csrf_token, s.mfa, s.method
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now()`, tokenHash(token)), &sess.CSRF, &sess.MFA, &sess.Method)
	if err != nil {
		return nil, err
	}
	sess.User = u
	return &sess, nil
}

// CompleteSession marks a session as fully authenticated (2FA passed) and
// extends it to ttl. The session gets a new token and a new CSRF token, which
// are returned: whoever knew the old ones is left without a session.
func (s *Store) CompleteSession(ctx context.Context, token string, ttl time.Duration) (newToken, csrf string, err error) {
	newToken, csrf = randomToken(32), randomToken(24)
	tag, err := s.Pool.Exec(ctx, `UPDATE sessions SET mfa='', expires_at=$2, token_hash=$3, csrf_token=$4 WHERE token_hash=$1`,
		tokenHash(token), time.Now().Add(ttl), tokenHash(newToken), csrf)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return newToken, csrf, err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, tokenHash(token))
	return err
}

// DeleteOtherSessions signs a user out everywhere except the given session.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keepToken string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND token_hash<>$2`, userID, tokenHash(keepToken))
	return err
}

// ---------------------------------------------------------------- key/value settings

// GetSetting returns a raw setting value ("" when unset).
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.Pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, value)
	return err
}
