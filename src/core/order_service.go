package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Order struct {
	OrderID         string    `json:"order_id"`
	TenantID        string    `json:"tenant_id"`
	CreatedBy       string    `json:"created_by"`
	CreatedByEmail  string    `json:"created_by_email,omitempty"`
	CustomerName    string    `json:"customer_name"`
	CustomerEmail   string    `json:"customer_email"`
	CustomerPhone   string    `json:"customer_phone,omitempty"`
	ShippingAddress string    `json:"shipping_address,omitempty"`
	BillingAddress  string    `json:"billing_address,omitempty"`
	TotalAmount     float64   `json:"total_amount"`
	Currency        string    `json:"currency"`
	Status          string    `json:"status"`
	Notes           string    `json:"notes,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	Items           []OrderItem `json:"items,omitempty"`
}

type OrderItem struct {
	ItemID      string    `json:"item_id"`
	OrderID     string    `json:"order_id"`
	ProductName string    `json:"product_name"`
	ProductSKU  string    `json:"product_sku,omitempty"`
	Quantity    int       `json:"quantity"`
	UnitPrice   float64   `json:"unit_price"`
	TotalPrice  float64   `json:"total_price"`
	CreatedAt   time.Time `json:"created_at"`
}

type CreateOrderRequest struct {
	CustomerName    string      `json:"customer_name"`
	CustomerEmail   string      `json:"customer_email"`
	CustomerPhone   string      `json:"customer_phone,omitempty"`
	ShippingAddress string      `json:"shipping_address,omitempty"`
	BillingAddress  string      `json:"billing_address,omitempty"`
	TotalAmount     float64     `json:"total_amount"`
	Currency        string      `json:"currency,omitempty"`
	Status          string      `json:"status,omitempty"`
	Notes           string      `json:"notes,omitempty"`
	Items           []ItemRequest `json:"items"`
}

type ItemRequest struct {
	ProductName string  `json:"product_name"`
	ProductSKU  string  `json:"product_sku,omitempty"`
	Quantity    int     `json:"quantity"`
	UnitPrice   float64 `json:"unit_price"`
}

type OrderComment struct {
	CommentID  string    `json:"comment_id"`
	OrderID    string    `json:"order_id"`
	TenantID   string    `json:"tenant_id"`
	UserID     string    `json:"user_id"`
	UserEmail  string    `json:"user_email,omitempty"`
	UserType   string    `json:"user_type"`
	Comment    string    `json:"comment"`
	IsInternal bool      `json:"is_internal,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type AddCommentRequest struct {
	UserType   string `json:"user_type"`
	Comment    string `json:"comment"`
	IsInternal bool   `json:"is_internal,omitempty"`
}

type UpdateOrderRequest struct {
	CustomerName    *string `json:"customer_name,omitempty"`
	CustomerEmail   *string `json:"customer_email,omitempty"`
	CustomerPhone   *string `json:"customer_phone,omitempty"`
	ShippingAddress *string `json:"shipping_address,omitempty"`
	BillingAddress  *string `json:"billing_address,omitempty"`
	TotalAmount     *float64 `json:"total_amount,omitempty"`
	Currency        *string `json:"currency,omitempty"`
	Status          *string `json:"status,omitempty"`
	Notes           *string `json:"notes,omitempty"`
}

var ValidOrderStatuses = map[string]bool{
	"pending": true, "processing": true, "shipped": true,
	"delivered": true, "cancelled": true, "refunded": true,
}

type OrderService struct {
	pool *pgxpool.Pool
}

type DBConfig struct {
	Host            string
	Port            int
	Database        string
	User            string
	Password        string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
}

func NewOrderService(config DBConfig) (*OrderService, error) {
	connStr := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=require",
		config.User, config.Password, config.Host, config.Port, config.Database)

	poolConfig, err := pgxpool.ParseConfig(connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection: %w", err)
	}

	if config.MaxConns > 0 {
		poolConfig.MaxConns = config.MaxConns
	} else {
		poolConfig.MaxConns = 25
	}
	if config.MinConns > 0 {
		poolConfig.MinConns = config.MinConns
	} else {
		poolConfig.MinConns = 5
	}
	if config.MaxConnLifetime > 0 {
		poolConfig.MaxConnLifetime = config.MaxConnLifetime
	} else {
		poolConfig.MaxConnLifetime = 5 * time.Minute
	}

	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create pool: %w", err)
	}

	if err := pool.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to ping: %w", err)
	}

	return &OrderService{pool: pool}, nil
}

func (s *OrderService) Close() { s.pool.Close() }

func (s *OrderService) CreateOrder(tenantID, userID string, req CreateOrderRequest, userEmail string) (*Order, error) {
	if err := s.validateCreateOrderRequest(req); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(context.Background())
	if err != nil {
		return nil, fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(context.Background())

	orderID := uuid.New().String()
	currency := req.Currency
	if currency == "" {
		currency = "USD"
	}
	status := req.Status
	if status == "" {
		status = "pending"
	}

	now := time.Now().UTC()
	_, err = tx.Exec(context.Background(), `INSERT INTO orders (order_id, tenant_id, created_by, created_by_email, customer_name, customer_email, customer_phone, shipping_address, billing_address, total_amount, currency, status, notes, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		orderID, tenantID, userID, userEmail, req.CustomerName, req.CustomerEmail, req.CustomerPhone, req.ShippingAddress, req.BillingAddress, req.TotalAmount, currency, status, req.Notes, now, now)
	if err != nil {
		return nil, fmt.Errorf("failed to insert order: %w", err)
	}

	for _, item := range req.Items {
		itemID := uuid.New().String()
		totalPrice := float64(item.Quantity) * item.UnitPrice
		_, err = tx.Exec(context.Background(), `INSERT INTO order_items (item_id, order_id, product_name, product_sku, quantity, unit_price, total_price, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			itemID, orderID, item.ProductName, item.ProductSKU, item.Quantity, item.UnitPrice, totalPrice, now)
		if err != nil {
			return nil, fmt.Errorf("failed to insert item: %w", err)
		}
	}

	if err := tx.Commit(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}

	return s.GetOrder(orderID, tenantID)
}

func (s *OrderService) GetOrder(orderID, tenantID string) (*Order, error) {
	var order Order
	err := s.pool.QueryRow(context.Background(), `SELECT order_id, tenant_id, created_by, created_by_email, customer_name, customer_email, customer_phone, shipping_address, billing_address, total_amount, currency, status, notes, created_at, updated_at FROM orders WHERE order_id = $1 AND tenant_id = $2`,
		orderID, tenantID).Scan(&order.OrderID, &order.TenantID, &order.CreatedBy, &order.CreatedByEmail, &order.CustomerName, &order.CustomerEmail, &order.CustomerPhone, &order.ShippingAddress, &order.BillingAddress, &order.TotalAmount, &order.Currency, &order.Status, &order.Notes, &order.CreatedAt, &order.UpdatedAt)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get order: %w", err)
	}

	rows, err := s.pool.Query(context.Background(), "SELECT item_id, order_id, product_name, product_sku, quantity, unit_price, total_price, created_at FROM order_items WHERE order_id = $1", orderID)
	if err != nil {
		return nil, fmt.Errorf("failed to get items: %w", err)
	}
	defer rows.Close()

	var items []OrderItem
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ItemID, &item.OrderID, &item.ProductName, &item.ProductSKU, &item.Quantity, &item.UnitPrice, &item.TotalPrice, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	order.Items = items
	return &order, nil
}

func (s *OrderService) ListOrders(tenantID string, userID *string, limit, offset int) ([]Order, error) {
	var rows pgx.Rows
	var err error

	if userID != nil {
		rows, err = s.pool.Query(context.Background(), `SELECT order_id, tenant_id, created_by, created_by_email, customer_name, customer_email, customer_phone, shipping_address, billing_address, total_amount, currency, status, notes, created_at, updated_at FROM orders WHERE tenant_id = $1 AND created_by = $2 ORDER BY created_at DESC LIMIT $3 OFFSET $4`, tenantID, *userID, limit, offset)
	} else {
		rows, err = s.pool.Query(context.Background(), `SELECT order_id, tenant_id, created_by, created_by_email, customer_name, customer_email, customer_phone, shipping_address, billing_address, total_amount, currency, status, notes, created_at, updated_at FROM orders WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`, tenantID, limit, offset)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to list: %w", err)
	}
	defer rows.Close()

	var orders []Order
	for rows.Next() {
		var order Order
		if err := rows.Scan(&order.OrderID, &order.TenantID, &order.CreatedBy, &order.CreatedByEmail, &order.CustomerName, &order.CustomerEmail, &order.CustomerPhone, &order.ShippingAddress, &order.BillingAddress, &order.TotalAmount, &order.Currency, &order.Status, &order.Notes, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, nil
}

func (s *OrderService) validateCreateOrderRequest(req CreateOrderRequest) error {
	if req.CustomerName == "" {
		return errors.New("customer_name is required")
	}
	if req.CustomerEmail == "" {
		return errors.New("customer_email is required")
	}
	if req.TotalAmount <= 0 {
		return errors.New("total_amount must be greater than 0")
	}
	if len(req.Items) == 0 {
		return errors.New("at least one item is required")
	}
	for i, item := range req.Items {
		if item.ProductName == "" {
			return fmt.Errorf("item %d: product_name required", i)
		}
		if item.Quantity <= 0 {
			return fmt.Errorf("item %d: quantity must be > 0", i)
		}
		if item.UnitPrice <= 0 {
			return fmt.Errorf("item %d: unit_price must be > 0", i)
		}
	}
	return nil
}

func (s *OrderService) UpdateOrder(orderID, tenantID string, req UpdateOrderRequest) (*Order, error) {
	existingOrder, err := s.GetOrder(orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to check order: %w", err)
	}
	if existingOrder == nil {
		return nil, nil
	}

	if req.Status != nil && !ValidOrderStatuses[*req.Status] {
		return nil, fmt.Errorf("invalid status: %s", *req.Status)
	}
	if req.TotalAmount != nil && *req.TotalAmount <= 0 {
		return nil, errors.New("total_amount must be > 0")
	}

	updates := []string{}
	args := []interface{}{}
	argNum := 1

	setField := func(field string, value interface{}) {
		updates = append(updates, fmt.Sprintf("%s = $%d", field, argNum))
		args = append(args, value)
		argNum++
	}

	if req.CustomerName != nil {
		setField("customer_name", *req.CustomerName)
	}
	if req.CustomerEmail != nil {
		setField("customer_email", *req.CustomerEmail)
	}
	if req.CustomerPhone != nil {
		setField("customer_phone", *req.CustomerPhone)
	}
	if req.ShippingAddress != nil {
		setField("shipping_address", *req.ShippingAddress)
	}
	if req.BillingAddress != nil {
		setField("billing_address", *req.BillingAddress)
	}
	if req.TotalAmount != nil {
		setField("total_amount", *req.TotalAmount)
	}
	if req.Currency != nil {
		setField("currency", *req.Currency)
	}
	if req.Status != nil {
		setField("status", *req.Status)
	}
	if req.Notes != nil {
		setField("notes", *req.Notes)
	}

	setField("updated_at", time.Now().UTC())
	args = append(args, orderID, tenantID)

	query := fmt.Sprintf("UPDATE orders SET %s WHERE order_id = $%d AND tenant_id = $%d", strings.Join(updates, ", "), argNum-1, argNum)

	_, err = s.pool.Exec(context.Background(), query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to update: %w", err)
	}

	return s.GetOrder(orderID, tenantID)
}

func (s *OrderService) AddComment(orderID, tenantID, userID, userEmail string, req AddCommentRequest) (*OrderComment, error) {
	if req.UserType != "buyer" && req.UserType != "seller" {
		return nil, errors.New("user_type must be 'buyer' or 'seller'")
	}
	if strings.TrimSpace(req.Comment) == "" {
		return nil, errors.New("comment cannot be empty")
	}

	order, err := s.GetOrder(orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to verify order: %w", err)
	}
	if order == nil {
		return nil, nil
	}

	commentID := uuid.New().String()
	now := time.Now().UTC()

	_, err = s.pool.Exec(context.Background(), `INSERT INTO order_comments (comment_id, order_id, tenant_id, user_id, user_email, user_type, comment, is_internal, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		commentID, orderID, tenantID, userID, userEmail, req.UserType, strings.TrimSpace(req.Comment), req.IsInternal, now)
	if err != nil {
		return nil, fmt.Errorf("failed to insert comment: %w", err)
	}

	return s.GetComment(commentID, tenantID)
}

func (s *OrderService) GetComment(commentID, tenantID string) (*OrderComment, error) {
	var comment OrderComment
	err := s.pool.QueryRow(context.Background(), `SELECT comment_id, order_id, tenant_id, user_id, user_email, user_type, comment, is_internal, created_at FROM order_comments WHERE comment_id = $1 AND tenant_id = $2`,
		commentID, tenantID).Scan(&comment.CommentID, &comment.OrderID, &comment.TenantID, &comment.UserID, &comment.UserEmail, &comment.UserType, &comment.Comment, &comment.IsInternal, &comment.CreatedAt)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get comment: %w", err)
	}
	return &comment, nil
}

func (s *OrderService) GetOrderComments(orderID, tenantID string) ([]OrderComment, error) {
	order, err := s.GetOrder(orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to verify order: %w", err)
	}
	if order == nil {
		return nil, nil
	}

	rows, err := s.pool.Query(context.Background(), `SELECT comment_id, order_id, tenant_id, user_id, user_email, user_type, comment, is_internal, created_at FROM order_comments WHERE order_id = $1 AND tenant_id = $2 ORDER BY created_at DESC`, orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to get comments: %w", err)
	}
	defer rows.Close()

	var comments []OrderComment
	for rows.Next() {
		var comment OrderComment
		if err := rows.Scan(&comment.CommentID, &comment.OrderID, &comment.TenantID, &comment.UserID, &comment.UserEmail, &comment.UserType, &comment.Comment, &comment.IsInternal, &comment.CreatedAt); err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, nil
}
