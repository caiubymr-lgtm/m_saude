package security

import (
	"context"
	"errors"
	"strings"
)

type Role string

const (
	RolePatient  Role = "patient"
	RoleDoctor   Role = "doctor"
	RoleHospital Role = "hospital"
	RoleAdmin    Role = "admin"
	RoleExternal Role = "external"
)

type Principal struct {
	Subject   string `json:"subject"`
	Role      Role   `json:"role"`
	PatientID string `json:"patient_id,omitempty"`
}

type Authenticator interface {
	Authenticate(ctx context.Context, bearerToken string) (Principal, error)
}

var ErrInvalidToken = errors.New("invalid bearer token")

type StaticTokenAuthenticator struct {
	tokens map[string]Principal
}

func NewStaticTokenAuthenticator(tokens map[string]Principal) StaticTokenAuthenticator {
	return StaticTokenAuthenticator{tokens: tokens}
}

func (a StaticTokenAuthenticator) Authenticate(_ context.Context, bearerToken string) (Principal, error) {
	principal, ok := a.tokens[bearerToken]
	if !ok {
		return Principal{}, ErrInvalidToken
	}
	return principal, nil
}

func ParseStaticTokens(raw string) map[string]Principal {
	tokens := map[string]Principal{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.Split(item, ":")
		if len(parts) < 3 {
			continue
		}
		token := strings.TrimSpace(parts[0])
		subject := strings.TrimSpace(parts[1])
		role := Role(strings.TrimSpace(parts[2]))
		patientID := ""
		if len(parts) >= 4 {
			patientID = strings.TrimSpace(parts[3])
		}
		if token == "" || subject == "" || role == "" {
			continue
		}
		tokens[token] = Principal{
			Subject:   subject,
			Role:      role,
			PatientID: patientID,
		}
	}
	return tokens
}

type contextKey string

const principalContextKey contextKey = "principal"

func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey).(Principal)
	return principal, ok
}
