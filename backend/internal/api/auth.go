package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type ctxUser struct{}

const tokenTTL = 24 * time.Hour

func (s *Server) issueToken(email string) (string, time.Time, error) {
	exp := time.Now().Add(tokenTTL)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   email,
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(exp),
		Issuer:    "pulsegate",
	})
	signed, err := tok.SignedString(s.jwtSecret)
	return signed, exp, err
}

func (s *Server) parseToken(raw string) (string, bool) {
	var claims jwt.RegisteredClaims
	tok, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) { return s.jwtSecret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("pulsegate"), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid || claims.Subject == "" {
		return "", false
	}
	return claims.Subject, true
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeError(w, 401, "unauthorized", "missing bearer token")
			return
		}
		email, ok := s.parseToken(raw)
		if !ok {
			writeError(w, 401, "unauthorized", "invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUser{}, email)))
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ok, _ := s.loginLimit.Allow(host, time.Now()); !ok {
		writeError(w, 429, "rate_limited", "too many login attempts, try again in a minute")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := s.db.UserByEmail(r.Context(), strings.TrimSpace(in.Email))
	// compare even when the user is missing so timing does not reveal which emails exist
	hash := s.dummyHash
	if err == nil {
		hash = []byte(u.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil || err != nil {
		writeError(w, 401, "invalid_credentials", "email or password is wrong")
		return
	}
	tok, exp, err := s.issueToken(u.Email)
	if err != nil {
		writeError(w, 500, "internal", "could not issue token")
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok, "expires_at": exp, "user": map[string]string{"email": u.Email}})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"email": r.Context().Value(ctxUser{}).(string)})
}

// HashPassword is used when seeding the admin user.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}
