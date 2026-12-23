package auth

import (
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBearerScope(t *testing.T) {
	key := uuid.NewString()
	admin, _ := GenerateToken("one", "one@example.invalid", "admin", key, 1)
	farmer, _ := GenerateToken("two", "two@example.invalid", "farmer", key, 1)
	withoutExpiry, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{UserID: "one", Role: "admin"}).SignedString([]byte(key))
	h := Middleware(key)(RequireAdmin()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetUserFromContext(r.Context()).UserID != "one" {
			t.Fatal("wrong subject")
		}
		w.WriteHeader(204)
	})))
	for _, tc := range []struct {
		path, header string
		code         int
	}{{"/", "", 401}, {"/", "Bearer " + withoutExpiry, 401}, {"/", "Bearer " + farmer, 403}, {"/", "Bearer " + admin, 204}, {"/api/v1/ws?token=" + admin, "", 204}, {"/api/v1/users/me?token=" + admin, "", 401}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Authorization", tc.header)
		h.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Errorf("expected %d, got %d", tc.code, w.Code)
		}
	}
}
