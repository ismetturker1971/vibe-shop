package cart

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"vibe-shop/internal/product"
)

// Errors returned by the repository, mapped to HTTP status codes by the handler.
var (
	// ErrCartNotFound is returned when a cart id does not exist.
	ErrCartNotFound = errors.New("cart: cart not found")
	// ErrProductNotFound is returned when adding a product that does not exist.
	ErrProductNotFound = errors.New("cart: product not found")
	// ErrItemNotFound is returned when removing an item that is not in the cart.
	ErrItemNotFound = errors.New("cart: item not found")
)

// Repository reads and writes carts in storage.
type Repository interface {
	Create(ctx context.Context) (View, error)
	Get(ctx context.Context, cartID string) (View, error)
	AddItem(ctx context.Context, cartID string, in AddItemInput) (View, error)
	RemoveItem(ctx context.Context, cartID string, productID uint) error
}

type gormRepository struct {
	db *gorm.DB
}

// NewRepository builds a Repository backed by the given GORM connection.
func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) Create(ctx context.Context) (View, error) {
	c := cart{ID: uuid.NewString()}
	if err := r.db.WithContext(ctx).Create(&c).Error; err != nil {
		return View{}, fmt.Errorf("cart: create: %w", err)
	}
	return View{ID: c.ID, Items: []ItemView{}, Total: product.Money{Decimal: decimal.Zero}}, nil
}

func (r *gormRepository) Get(ctx context.Context, cartID string) (View, error) {
	if err := r.ensureCart(ctx, cartID); err != nil {
		return View{}, err
	}
	return r.view(ctx, cartID)
}

func (r *gormRepository) AddItem(ctx context.Context, cartID string, in AddItemInput) (View, error) {
	if err := r.ensureCart(ctx, cartID); err != nil {
		return View{}, err
	}

	var products int64
	if err := r.db.WithContext(ctx).Table("products").
		Where("id = ?", in.ProductID).Count(&products).Error; err != nil {
		return View{}, fmt.Errorf("cart: product lookup: %w", err)
	}
	if products == 0 {
		return View{}, ErrProductNotFound
	}

	// Adding a product already in the cart bumps its quantity instead of
	// creating a second line, thanks to the (cart_id, product_id) unique index.
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO cart_items (cart_id, product_id, quantity)
		VALUES (?, ?, ?)
		ON CONFLICT (cart_id, product_id)
		DO UPDATE SET quantity = cart_items.quantity + EXCLUDED.quantity`,
		cartID, in.ProductID, in.Quantity).Error
	if err != nil {
		return View{}, fmt.Errorf("cart: add item: %w", err)
	}

	return r.view(ctx, cartID)
}

func (r *gormRepository) RemoveItem(ctx context.Context, cartID string, productID uint) error {
	res := r.db.WithContext(ctx).
		Where("cart_id = ? AND product_id = ?", cartID, productID).
		Delete(&cartItem{})
	if res.Error != nil {
		return fmt.Errorf("cart: remove item: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrItemNotFound
	}
	return nil
}

// ensureCart returns ErrCartNotFound unless a cart with the given id exists.
func (r *gormRepository) ensureCart(ctx context.Context, cartID string) error {
	var count int64
	if err := r.db.WithContext(ctx).Model(&cart{}).
		Where("id = ?", cartID).Count(&count).Error; err != nil {
		return fmt.Errorf("cart: lookup: %w", err)
	}
	if count == 0 {
		return ErrCartNotFound
	}
	return nil
}

// view builds the cart response by joining its items with the products table,
// pricing each line at the product's current price (live pricing).
func (r *gormRepository) view(ctx context.Context, cartID string) (View, error) {
	type row struct {
		ProductID uint
		Name      string
		Price     product.Money
		Quantity  int
	}
	var rows []row
	err := r.db.WithContext(ctx).
		Table("cart_items AS ci").
		Select("ci.product_id, p.name, p.price, ci.quantity").
		Joins("JOIN products p ON p.id = ci.product_id").
		Where("ci.cart_id = ?", cartID).
		Order("ci.id").
		Scan(&rows).Error
	if err != nil {
		return View{}, fmt.Errorf("cart: load items: %w", err)
	}

	items := make([]ItemView, 0, len(rows))
	total := decimal.Zero
	for _, it := range rows {
		subtotal := it.Price.Mul(decimal.NewFromInt(int64(it.Quantity)))
		total = total.Add(subtotal)
		items = append(items, ItemView{
			ProductID: it.ProductID,
			Name:      it.Name,
			Price:     it.Price,
			Quantity:  it.Quantity,
			Subtotal:  product.Money{Decimal: subtotal},
		})
	}
	return View{ID: cartID, Items: items, Total: product.Money{Decimal: total}}, nil
}
