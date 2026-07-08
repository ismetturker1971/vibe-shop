// Package cart serves the shopping-cart endpoints.
package cart

import (
	"errors"
	"fmt"

	"vibe-shop/internal/product"
)

// cart is a row in the carts table. The id is a server-generated UUID; there is
// no auth yet, so the client identifies its cart by carrying this id.
type cart struct {
	ID string `gorm:"column:id;type:uuid;default:gen_random_uuid()"`
}

// TableName pins the GORM table name to the migration's table name.
func (cart) TableName() string { return "carts" }

// cartItem is a row in the cart_items table: a product and its quantity inside
// one cart. Price is deliberately not stored — the cart total is computed from
// the product's current price when the cart is read (live pricing).
type cartItem struct {
	ID        uint   `gorm:"column:id;primaryKey"`
	CartID    string `gorm:"column:cart_id;type:uuid"`
	ProductID uint   `gorm:"column:product_id"`
	Quantity  int    `gorm:"column:quantity"`
}

// TableName pins the GORM table name to the migration's table name.
func (cartItem) TableName() string { return "cart_items" }

// maxQuantity caps how many units of a product a single request may add, so a
// typo can't create an absurd line item.
const maxQuantity = 1000

// AddItemInput is the client-supplied payload for adding a product to a cart.
type AddItemInput struct {
	ProductID uint `json:"product_id"`
	Quantity  int  `json:"quantity"`
}

// Validate reports the first violated rule, or nil if the input is acceptable.
func (in AddItemInput) Validate() error {
	if in.ProductID == 0 {
		return errors.New("product_id must be a positive integer")
	}
	if in.Quantity <= 0 {
		return errors.New("quantity must be greater than zero")
	}
	if in.Quantity > maxQuantity {
		return fmt.Errorf("quantity must be at most %d", maxQuantity)
	}
	return nil
}

// ItemView is one line in a cart response, priced at the product's current price.
type ItemView struct {
	ProductID uint          `json:"product_id"`
	Name      string        `json:"name"`
	Price     product.Money `json:"price"`
	Quantity  int           `json:"quantity"`
	Subtotal  product.Money `json:"subtotal"`
}

// View is the full cart response: its id, its lines, and the summed total.
type View struct {
	ID    string        `json:"id"`
	Items []ItemView    `json:"items"`
	Total product.Money `json:"total"`
}
