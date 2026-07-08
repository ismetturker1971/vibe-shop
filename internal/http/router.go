// Package http wires HTTP routes to their handlers.
package http

import (
	"net/http"

	"vibe-shop/internal/cart"
	"vibe-shop/internal/health"
	"vibe-shop/internal/product"
)

// NewRouter builds the application's HTTP handler with all routes registered.
func NewRouter(products *product.Handler, carts *cart.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health.Handler)
	mux.HandleFunc("GET /api/products", products.List)
	mux.HandleFunc("GET /api/products/{id}", products.GetByID)
	mux.HandleFunc("POST /api/products", products.Create)
	mux.HandleFunc("PUT /api/products/{id}", products.Update)
	mux.HandleFunc("DELETE /api/products/{id}", products.Delete)
	mux.HandleFunc("POST /api/cart", carts.Create)
	mux.HandleFunc("GET /api/cart/{id}", carts.Get)
	mux.HandleFunc("POST /api/cart/{id}/items", carts.AddItem)
	mux.HandleFunc("DELETE /api/cart/{id}/items/{productId}", carts.RemoveItem)
	return mux
}
