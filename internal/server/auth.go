package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"infmonitor/internal/model"
)

func token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func hash(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func passwordHash(p string) (string, error) {
	if len(p) < 12 || len(p) > 72 {
		return "", errors.New("password must contain 12–72 bytes")
	}
	b, e := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), e
}

func (a *App) Bootstrap(email, password string) error {
	var count int
	if err := a.Store.DB.QueryRow("SELECT count(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if email == "" || password == "" {
		return errors.New("first startup requires --admin-email and INFMONITOR_ADMIN_PASSWORD (12–72 bytes)")
	}
	if !validEmail(email) {
		return errors.New("invalid administrator email")
	}
	p, e := passwordHash(password)
	if e != nil {
		return e
	}
	_, e = a.Store.DB.Exec("INSERT INTO users(id,email,name,role,password,created) VALUES(?,?,?,'admin',?,?)", token(), strings.ToLower(email), "Administrator", p, time.Now().Unix())
	return e
}

func (a *App) user(r *http.Request) (model.User, error) {
	var u model.User
	c, e := r.Cookie("infmonitor_session")
	if e != nil {
		return u, e
	}
	e = a.Store.DB.QueryRowContext(r.Context(), `SELECT u.id,u.email,u.name,u.role,u.totp<>'' FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token=? AND s.expires>?`, hash(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.TOTPEnabled)
	return u, e
}

func (a *App) session(w http.ResponseWriter, r *http.Request, u model.User) {
	t := token()
	expiry := time.Now().Add(7 * 24 * time.Hour)
	if _, e := a.Store.DB.ExecContext(r.Context(), "INSERT INTO sessions VALUES(?,?,?)", hash(t), u.ID, expiry.Unix()); e != nil {
		fail(w, 500, "Could not create session")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "infmonitor_session", Value: t, Path: "/", HttpOnly: true, Secure: a.SecureCookies, SameSite: http.SameSiteStrictMode, Expires: expiry, MaxAge: 7 * 86400})
	reply(w, 200, u)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if !a.allowLogin(r.RemoteAddr) {
		fail(w, 429, "Too many attempts. Try again in a minute.")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	var u model.User
	var pass, secret string
	var last int64
	err := a.Store.DB.QueryRowContext(r.Context(), "SELECT id,email,name,role,password,totp,totp_last FROM users WHERE email=?", strings.ToLower(strings.TrimSpace(in.Email))).Scan(&u.ID, &u.Email, &u.Name, &u.Role, &pass, &secret, &last)
	if err != nil {
		pass = a.dummyPassword
	}
	passwordOK := bcrypt.CompareHashAndPassword([]byte(pass), []byte(in.Password)) == nil
	if err != nil || !passwordOK {
		fail(w, 401, "Invalid email, password, or authentication code")
		return
	}
	if secret != "" {
		counter, ok := verifyTOTP(secret, in.Code, time.Now())
		if !ok || counter <= last {
			fail(w, 401, "Invalid email, password, or authentication code")
			return
		}
		res, e := a.Store.DB.ExecContext(r.Context(), "UPDATE users SET totp_last=? WHERE id=? AND totp_last<?", counter, u.ID, counter)
		if e != nil {
			fail(w, 500, "Authentication failed")
			return
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			fail(w, 401, "Authentication code already used")
			return
		}
		u.TOTPEnabled = true
	}
	a.Store.Audit(u.Email, "login", u.ID)
	a.session(w, r, u)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request, u model.User) {
	if c, e := r.Cookie("infmonitor_session"); e == nil {
		_, _ = a.Store.DB.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=?", hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "infmonitor_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.SecureCookies, SameSite: http.SameSiteStrictMode})
	reply(w, 200, map[string]bool{"ok": true})
}

func totpSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}
func totpCode(secret string, counter int64) string {
	key, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if e != nil {
		return ""
	}
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(counter))
	h := hmac.New(sha1.New, key)
	h.Write(b)
	s := h.Sum(nil)
	off := s[len(s)-1] & 15
	v := binary.BigEndian.Uint32(s[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000)
}
func verifyTOTP(secret, code string, now time.Time) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, delta := range []int64{0, -1, 1} {
		c := now.Unix()/30 + delta
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, c)), []byte(code)) == 1 {
			return c, true
		}
	}
	return 0, false
}

func (a *App) security(w http.ResponseWriter, r *http.Request, u model.User) {
	var in struct {
		Action      string `json:"action"`
		Password    string `json:"password"`
		NewPassword string `json:"newPassword"`
		Code        string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	var pass, secret, pending string
	err := a.Store.DB.QueryRowContext(r.Context(), "SELECT password,totp,totp_pending FROM users WHERE id=?", u.ID).Scan(&pass, &secret, &pending)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(pass), []byte(in.Password)) != nil {
		fail(w, 401, "Incorrect current password")
		return
	}
	if secret != "" {
		if _, ok := verifyTOTP(secret, in.Code, time.Now()); !ok {
			fail(w, 401, "Authentication code required")
			return
		}
	}
	switch in.Action {
	case "setup-totp":
		if secret != "" {
			fail(w, 409, "Two-factor authentication is already enabled")
			return
		}
		pending = totpSecret()
		_, err = a.Store.DB.ExecContext(r.Context(), "UPDATE users SET totp_pending=? WHERE id=?", pending, u.ID)
		if err == nil {
			reply(w, 200, map[string]string{"secret": pending})
			return
		}
	case "enable-totp":
		if pending == "" {
			fail(w, 400, "Set up an authenticator first")
			return
		}
		counter, ok := verifyTOTP(pending, in.Code, time.Now())
		if !ok {
			fail(w, 400, "Incorrect authentication code")
			return
		}
		_, err = a.Store.DB.ExecContext(r.Context(), "UPDATE users SET totp=totp_pending,totp_pending='',totp_last=? WHERE id=?", counter, u.ID)
	case "disable-totp":
		_, err = a.Store.DB.ExecContext(r.Context(), "UPDATE users SET totp='',totp_pending='',totp_last=0 WHERE id=?", u.ID)
	case "password":
		var p string
		p, err = passwordHash(in.NewPassword)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		_, err = a.Store.DB.ExecContext(r.Context(), "UPDATE users SET password=? WHERE id=?", p, u.ID)
	default:
		fail(w, 400, "Unknown security action")
		return
	}
	if err != nil {
		fail(w, 500, "Could not update account security")
		return
	}
	_, _ = a.Store.DB.ExecContext(r.Context(), "DELETE FROM sessions WHERE user_id=?", u.ID)
	a.Store.Audit(u.Email, in.Action, u.ID)
	a.session(w, r, u)
}

func (a *App) acceptInvite(w http.ResponseWriter, r *http.Request) {
	if !a.allowLogin(r.RemoteAddr) {
		fail(w, 429, "Try again in a minute")
		return
	}
	var in struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(strings.TrimSpace(in.Name)) < 1 || len(in.Name) > 100 {
		fail(w, 400, "Enter a name (1–100 characters)")
		return
	}
	p, e := passwordHash(in.Password)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	a.Store.Write.Lock()
	defer a.Store.Write.Unlock()
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, 500, "Could not accept invitation")
		return
	}
	defer tx.Rollback()
	var u model.User
	e = tx.QueryRowContext(r.Context(), "DELETE FROM invites WHERE token=? AND expires>? RETURNING email,role", hash(in.Token), time.Now().Unix()).Scan(&u.Email, &u.Role)
	if errors.Is(e, sql.ErrNoRows) {
		fail(w, 400, "Invitation is invalid or expired")
		return
	}
	if e != nil {
		fail(w, 500, "Could not accept invitation")
		return
	}
	u.ID = token()
	u.Name = strings.TrimSpace(in.Name)
	_, e = tx.ExecContext(r.Context(), "INSERT INTO users(id,email,name,role,password,created) VALUES(?,?,?,?,?,?)", u.ID, u.Email, u.Name, u.Role, p, time.Now().Unix())
	if e != nil {
		fail(w, 409, "This account already exists")
		return
	}
	if e = tx.Commit(); e != nil {
		fail(w, 500, "Could not save account")
		return
	}
	a.Store.Audit(u.Email, "invite accepted", u.ID)
	a.session(w, r, u)
}
