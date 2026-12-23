package handlers

import (
	"net/http"

	"github.com/swiftlead/backend-swiftlet/internal/auth"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/services"
	"github.com/swiftlead/backend-swiftlet/pkg/response"
)

// Unscoped list queries are reserved for authenticated administrators.
func ownerFilter(r *http.Request) string {
	claims := auth.GetUserFromContext(r.Context())
	if claims.Role == models.RoleAdmin {
		return ""
	}
	return claims.UserID
}

// Check the decoded body before writes; a supplied node must belong to this site.
type SiteAccess struct {
	Sites *services.RBWService
	Nodes *services.NodeService
}

func (a SiteAccess) allow(w http.ResponseWriter, r *http.Request, site string, node *string) bool {
	claims := auth.GetUserFromContext(r.Context())
	if site == "" {
		response.BadRequest(w, "Missing rbw_id")
		return false
	}
	if claims == nil || !a.Sites.CheckOwnership(r.Context(), site, claims.UserID, claims.Role) {
		response.Forbidden(w, "Site access denied")
		return false
	}
	if node != nil {
		n, err := a.Nodes.GetByID(r.Context(), *node)
		if err != nil || n.RBWID != site {
			response.BadRequest(w, "Node not in this site")
			return false
		}
	}
	return true
}
