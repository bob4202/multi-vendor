package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"ecommerce/backend/internal/db"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type storefrontBranchContextKey struct{}

// requireStorefrontKey finds the one branch a storefront request is for.
// The storefront app has one key for every store (STOREFRONT_API_KEY), and
// names the store with X-Store-Host, the address the customer used: the
// branch whose storefront URL has that host. No branch ID is ever in the URL.
func (s *Server) requireStorefrontKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := bearerToken(r)
		if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(s.storefrontKey)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid api key")
			return
		}
		host := storeHost(r.Header.Get(storeHostHeader))
		if host == "" {
			writeError(w, http.StatusBadRequest, "missing "+storeHostHeader+" header")
			return
		}
		branch, err := s.queries.GetBranchByStorefrontHost(r.Context(), &host)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "shop not found")
			return
		}
		if err != nil {
			s.internalError(w, r, err)
			return
		}

		ctx := context.WithValue(r.Context(), storefrontBranchContextKey{}, branch)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

const storeHostHeader = "X-Store-Host"

// storeHost turns "Leeds.Example.com:3000" into "leeds.example.com", the
// form branches.storefront_host is kept in.
func storeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return h
}

func branchFromContext(ctx context.Context) (db.Branch, bool) {
	branch, ok := ctx.Value(storefrontBranchContextKey{}).(db.Branch)
	return branch, ok
}

func (s *Server) handleStorefrontListProducts(w http.ResponseWriter, r *http.Request) {
	branch, ok := branchFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid api key")
		return
	}
	if raw := r.URL.Query().Get("ids"); raw != "" {
		ids, err := parseProductIDs(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := s.listBranchProductsByID(r.Context(), branch.ID, ids)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	productQuery, err := parseProductQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := s.listBranchProducts(r.Context(), branch.ID, productQuery, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// maxLookupIDs is the max number of product IDs we'll accept in a single
// request.
const maxLookupIDs = 100

func parseProductIDs(raw string) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	ids := make([]uuid.UUID, 0)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := uuid.Parse(part)
		if err != nil {
			return nil, fmt.Errorf("invalid product id: %q", part)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("ids must contain at least one product id")
	}
	if len(ids) > maxLookupIDs {
		return nil, fmt.Errorf("too many ids: max %d", maxLookupIDs)
	}
	return ids, nil
}

func (s *Server) handleStorefrontGetProduct(w http.ResponseWriter, r *http.Request) {
	branch, ok := branchFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid api key")
		return
	}
	productID, err := productIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid product id")
		return
	}

	product, err := s.getBranchProduct(r.Context(), branch.ID, productID)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	// The storefront never sees deleted/unsellable items, even by direct id.
	if product.Deleted || product.CanBeSold == nil || !*product.CanBeSold {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (s *Server) handleStorefrontListCategories(w http.ResponseWriter, r *http.Request) {
	branch, ok := branchFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid api key")
		return
	}

	categories, err := s.listBranchCategories(r.Context(), branch.ID, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, categories)
}
