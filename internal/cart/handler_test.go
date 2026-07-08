package cart_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/gorm"

	"vibe-shop/internal/cart"
	"vibe-shop/internal/db"
	"vibe-shop/internal/migrate"
	"vibe-shop/migrations"
)

var (
	handler *cart.Handler
	prodA   uint // seeded product priced 10.00
	prodB   uint // seeded product priced 5.50
)

// TestMain starts one real Postgres container, applies every migration through
// the real runner (which also creates the carts tables), and seeds two products
// for the cart tests to reference.
func TestMain(m *testing.M) {
	ctx := context.Background()

	container, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("vibeshop"),
		postgres.WithUsername("vibeshop"),
		postgres.WithPassword("vibeshop"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		log.Fatalf("start postgres container: %v", err)
	}
	defer func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			log.Printf("terminate container: %v", err)
		}
	}()

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Fatalf("connection string: %v", err)
	}

	gormDB, err := db.Connect(dsn)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}

	if err := migrate.Run(gormDB, migrations.FS); err != nil {
		log.Fatalf("run migrations: %v", err)
	}

	if err := seed(gormDB); err != nil {
		log.Fatalf("seed data: %v", err)
	}

	handler = cart.NewHandler(cart.NewRepository(gormDB))

	os.Exit(m.Run())
}

func seed(gormDB *gorm.DB) error {
	if err := gormDB.Exec(
		`INSERT INTO products (name, price) VALUES (?, ?), (?, ?)`,
		"Cart Widget", 10.00, "Cart Gadget", 5.50,
	).Error; err != nil {
		return err
	}
	if err := gormDB.Raw(`SELECT id FROM products WHERE name = ?`, "Cart Widget").Scan(&prodA).Error; err != nil {
		return err
	}
	return gormDB.Raw(`SELECT id FROM products WHERE name = ?`, "Cart Gadget").Scan(&prodB).Error
}

// --- helpers -----------------------------------------------------------------

func createCart(t *testing.T) cart.View {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cart", nil)
	rec := httptest.NewRecorder()

	handler.Create(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("create cart: status = %d, want %d", rec.Code, http.StatusCreated)
	}
	var v cart.View
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatalf("create cart: decode: %v", err)
	}
	return v
}

func addItem(t *testing.T, cartID, body string) (int, cart.View) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cart/"+cartID+"/items", strings.NewReader(body))
	req.SetPathValue("id", cartID)
	rec := httptest.NewRecorder()

	handler.AddItem(rec, req)

	var v cart.View
	_ = json.NewDecoder(rec.Body).Decode(&v)
	return rec.Code, v
}

func getCart(t *testing.T, cartID string) (int, cart.View) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/cart/"+cartID, nil)
	req.SetPathValue("id", cartID)
	rec := httptest.NewRecorder()

	handler.Get(rec, req)

	var v cart.View
	_ = json.NewDecoder(rec.Body).Decode(&v)
	return rec.Code, v
}

func removeItem(t *testing.T, cartID string, productID uint) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/cart/%s/items/%d", cartID, productID), nil)
	req.SetPathValue("id", cartID)
	req.SetPathValue("productId", strconv.FormatUint(uint64(productID), 10))
	rec := httptest.NewRecorder()

	handler.RemoveItem(rec, req)
	return rec.Code
}

func itemBody(productID uint, quantity int) string {
	return fmt.Sprintf(`{"product_id":%d,"quantity":%d}`, productID, quantity)
}

// --- tests -------------------------------------------------------------------

func TestCreate_ReturnsEmptyCart(t *testing.T) {
	v := createCart(t)

	if v.ID == "" {
		t.Error("expected a non-empty cart id")
	}
	if len(v.Items) != 0 {
		t.Errorf("items = %v, want empty", v.Items)
	}
	if v.Total.StringFixed(2) != "0.00" {
		t.Errorf("total = %s, want 0.00", v.Total.StringFixed(2))
	}
}

func TestAddItem_ComputesSubtotalsAndTotal(t *testing.T) {
	c := createCart(t)

	status, v := addItem(t, c.ID, itemBody(prodA, 2))
	if status != http.StatusOK {
		t.Fatalf("add item: status = %d, want %d", status, http.StatusOK)
	}
	if len(v.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(v.Items))
	}
	if v.Items[0].Subtotal.StringFixed(2) != "20.00" || v.Total.StringFixed(2) != "20.00" {
		t.Errorf("subtotal/total = %s/%s, want 20.00/20.00",
			v.Items[0].Subtotal.StringFixed(2), v.Total.StringFixed(2))
	}

	// A second product adds a line and grows the total.
	status, v = addItem(t, c.ID, itemBody(prodB, 2))
	if status != http.StatusOK {
		t.Fatalf("add second item: status = %d, want %d", status, http.StatusOK)
	}
	if len(v.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(v.Items))
	}
	if v.Total.StringFixed(2) != "31.00" { // 2*10.00 + 2*5.50
		t.Errorf("total = %s, want 31.00", v.Total.StringFixed(2))
	}
}

func TestAddItem_SameProductBumpsQuantity(t *testing.T) {
	c := createCart(t)

	if status, _ := addItem(t, c.ID, itemBody(prodA, 2)); status != http.StatusOK {
		t.Fatalf("first add: status = %d", status)
	}
	status, v := addItem(t, c.ID, itemBody(prodA, 1))
	if status != http.StatusOK {
		t.Fatalf("second add: status = %d", status)
	}
	if len(v.Items) != 1 {
		t.Fatalf("items = %d, want 1 (no duplicate line)", len(v.Items))
	}
	if v.Items[0].Quantity != 3 || v.Total.StringFixed(2) != "30.00" {
		t.Errorf("quantity/total = %d/%s, want 3/30.00", v.Items[0].Quantity, v.Total.StringFixed(2))
	}
}

func TestAddItem_UnknownProductReturns404(t *testing.T) {
	c := createCart(t)
	if status, _ := addItem(t, c.ID, itemBody(999999, 1)); status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", status, http.StatusNotFound)
	}
}

func TestAddItem_InvalidInputReturns400(t *testing.T) {
	c := createCart(t)
	cases := map[string]string{
		"invalid JSON":     `{"product_id":`,
		"zero quantity":    itemBody(prodA, 0),
		"negative qty":     itemBody(prodA, -1),
		"missing product":  `{"quantity":1}`,
		"quantity too big": itemBody(prodA, 1001),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if status, _ := addItem(t, c.ID, body); status != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", status, http.StatusBadRequest)
			}
		})
	}
}

func TestAddItem_UnknownCartReturns404(t *testing.T) {
	const unknown = "11111111-1111-1111-1111-111111111111"
	if status, _ := addItem(t, unknown, itemBody(prodA, 1)); status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", status, http.StatusNotFound)
	}
}

func TestGet_UnknownCartReturns404(t *testing.T) {
	const unknown = "22222222-2222-2222-2222-222222222222"
	if status, _ := getCart(t, unknown); status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", status, http.StatusNotFound)
	}
}

func TestGet_InvalidIDReturns400(t *testing.T) {
	if status, _ := getCart(t, "not-a-uuid"); status != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", status, http.StatusBadRequest)
	}
}

func TestGet_ReflectsAddedItems(t *testing.T) {
	c := createCart(t)
	if status, _ := addItem(t, c.ID, itemBody(prodB, 4)); status != http.StatusOK {
		t.Fatalf("add: status = %d", status)
	}

	status, v := getCart(t, c.ID)
	if status != http.StatusOK {
		t.Fatalf("get: status = %d, want %d", status, http.StatusOK)
	}
	if len(v.Items) != 1 || v.Total.StringFixed(2) != "22.00" { // 4*5.50
		t.Errorf("got %+v, want 1 item total 22.00", v)
	}
}

func TestRemoveItem_RemovesThenGone(t *testing.T) {
	c := createCart(t)
	if status, _ := addItem(t, c.ID, itemBody(prodA, 1)); status != http.StatusOK {
		t.Fatalf("add: status = %d", status)
	}

	if code := removeItem(t, c.ID, prodA); code != http.StatusNoContent {
		t.Fatalf("remove: status = %d, want %d", code, http.StatusNoContent)
	}

	_, v := getCart(t, c.ID)
	if len(v.Items) != 0 {
		t.Errorf("items = %v, want empty after remove", v.Items)
	}

	// Removing again is a 404: the item is already gone.
	if code := removeItem(t, c.ID, prodA); code != http.StatusNotFound {
		t.Errorf("second remove: status = %d, want %d", code, http.StatusNotFound)
	}
}

func TestRemoveItem_InvalidProductIDReturns400(t *testing.T) {
	c := createCart(t)
	req := httptest.NewRequest(http.MethodDelete, "/api/cart/"+c.ID+"/items/abc", nil)
	req.SetPathValue("id", c.ID)
	req.SetPathValue("productId", "abc")
	rec := httptest.NewRecorder()

	handler.RemoveItem(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
