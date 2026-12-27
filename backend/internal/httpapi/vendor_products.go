package httpapi

import (
	"net/http"

	"ecommerce/backend/internal/portal"
)

// handleVendorCreateProduct adds a product typed in by hand to the branch.
// The vendor comes from the session; the branch was already checked to be
// the user's by the route group.
func (s *Server) handleVendorCreateProduct(w http.ResponseWriter, r *http.Request) {
	var req portal.ProductInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	branchID := vendorBranchID(r)
	id, err := s.portal.CreateProduct(ctx, principalFromContext(ctx).Vendor.ID, branchID, req)
	if s.writePortalError(w, r, err) {
		return
	}
	product, err := s.getBranchProduct(ctx, branchID, id)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// The new branch row holds exactly these prices.
	product.ShopPrice, product.OnlinePrice = req.ShopPrice, req.OnlinePrice
	writeJSON(w, http.StatusCreated, product)
}
