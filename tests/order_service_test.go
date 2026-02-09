package core

import (
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestValidateCreateOrderRequest(t *testing.T) {
	service := &OrderService{}

	tests := []struct {
		name    string
		request CreateOrderRequest
		wantErr bool
		errMsg  string
	}{
		{
			name: "Valid request",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items: []ItemRequest{
					{
						ProductName: "Widget",
						Quantity:    2,
						UnitPrice:   49.99,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "Missing customer name",
			request: CreateOrderRequest{
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items: []ItemRequest{
					{ProductName: "Widget", Quantity: 1, UnitPrice: 99.99},
				},
			},
			wantErr: true,
			errMsg:  "customer_name is required",
		},
		{
			name: "Missing customer email",
			request: CreateOrderRequest{
				CustomerName: "John Doe",
				TotalAmount:  99.99,
				Items: []ItemRequest{
					{ProductName: "Widget", Quantity: 1, UnitPrice: 99.99},
				},
			},
			wantErr: true,
			errMsg:  "customer_email is required",
		},
		{
			name: "Zero total amount",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   0,
				Items: []ItemRequest{
					{ProductName: "Widget", Quantity: 1, UnitPrice: 99.99},
				},
			},
			wantErr: true,
			errMsg:  "total_amount must be greater than 0",
		},
		{
			name: "No items",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items:         []ItemRequest{},
			},
			wantErr: true,
			errMsg:  "at least one item is required",
		},
		{
			name: "Item missing product name",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items: []ItemRequest{
					{Quantity: 1, UnitPrice: 99.99},
				},
			},
			wantErr: true,
			errMsg:  "item 0: product_name is required",
		},
		{
			name: "Item with zero quantity",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items: []ItemRequest{
					{ProductName: "Widget", Quantity: 0, UnitPrice: 99.99},
				},
			},
			wantErr: true,
			errMsg:  "item 0: quantity must be greater than 0",
		},
		{
			name: "Item with zero unit price",
			request: CreateOrderRequest{
				CustomerName:  "John Doe",
				CustomerEmail: "john@example.com",
				TotalAmount:   99.99,
				Items: []ItemRequest{
					{ProductName: "Widget", Quantity: 1, UnitPrice: 0},
				},
			},
			wantErr: true,
			errMsg:  "item 0: unit_price must be greater than 0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := service.validateCreateOrderRequest(tt.request)
			if tt.wantErr {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestCreateOrder(t *testing.T) {
	// Create mock database
	db, mock, err := sqlmock.New()
	assert.NoError(t, err)
	defer db.Close()

	service := &OrderService{db: db}

	orderID := uuid.New().String()
	itemID := uuid.New().String()
	tenantID := "tenant-123"
	userID := "user-456"

	request := CreateOrderRequest{
		CustomerName:  "John Doe",
		CustomerEmail: "john@example.com",
		TotalAmount:   99.99,
		Items: []ItemRequest{
			{
				ProductName: "Widget",
				ProductSKU:  "WDG-001",
				Quantity:    2,
				UnitPrice:   49.99,
			},
		},
	}

	// Expect transaction begin
	mock.ExpectBegin()

	// Expect order insert
	mock.ExpectExec("INSERT INTO orders").
		WithArgs(
			sqlmock.AnyArg(), // order_id (UUID)
			tenantID,
			userID,
			"test@example.com", // user email
			request.CustomerName,
			request.CustomerEmail,
			sqlmock.AnyArg(), // customer_phone
			sqlmock.AnyArg(), // shipping_address
			sqlmock.AnyArg(), // billing_address
			request.TotalAmount,
			"USD", // currency
			"pending", // status
			sqlmock.AnyArg(), // notes
			sqlmock.AnyArg(), // created_at
			sqlmock.AnyArg(), // updated_at
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	// Expect item insert
	mock.ExpectExec("INSERT INTO order_items").
		WithArgs(
			sqlmock.AnyArg(), // item_id
			sqlmock.AnyArg(), // order_id
			request.Items[0].ProductName,
			request.Items[0].ProductSKU,
			request.Items[0].Quantity,
			request.Items[0].UnitPrice,
			99.98, // total_price
			sqlmock.AnyArg(), // created_at
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	// Expect transaction commit
	mock.ExpectCommit()

	// Expect order fetch
	rows := sqlmock.NewRows([]string{
		"order_id", "tenant_id", "created_by", "created_by_email",
		"customer_name", "customer_email", "customer_phone",
		"shipping_address", "billing_address",
		"total_amount", "currency", "status", "notes",
		"created_at", "updated_at",
	}).AddRow(
		orderID, tenantID, userID, "test@example.com",
		request.CustomerName, request.CustomerEmail, "",
		"", "",
		request.TotalAmount, "USD", "pending", "",
		sql.NullTime{}, sql.NullTime{},
	)
	mock.ExpectQuery("SELECT (.+) FROM orders").
		WithArgs(sqlmock.AnyArg(), tenantID).
		WillReturnRows(rows)

	// Expect items fetch
	itemRows := sqlmock.NewRows([]string{
		"item_id", "order_id", "product_name", "product_sku",
		"quantity", "unit_price", "total_price", "created_at",
	}).AddRow(
		itemID, orderID, "Widget", "WDG-001",
		2, 49.99, 99.98, sql.NullTime{},
	)
	mock.ExpectQuery("SELECT (.+) FROM order_items").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(itemRows)

	// Create order
	order, err := service.CreateOrder(tenantID, userID, request, "test@example.com")

	// Assertions
	assert.NoError(t, err)
	assert.NotNil(t, order)
	assert.Equal(t, tenantID, order.TenantID)
	assert.Equal(t, request.CustomerName, order.CustomerName)
	assert.Len(t, order.Items, 1)

	// Verify all expectations were met
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGetOrder(t *testing.T) {
	db, mock, err := sqlmock.New()
	assert.NoError(t, err)
	defer db.Close()

	service := &OrderService{db: db}

	orderID := uuid.New().String()
	tenantID := "tenant-123"

	t.Run("Order found", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"order_id", "tenant_id", "created_by", "created_by_email",
			"customer_name", "customer_email", "customer_phone",
			"shipping_address", "billing_address",
			"total_amount", "currency", "status", "notes",
			"created_at", "updated_at",
		}).AddRow(
			orderID, tenantID, "user-123", "user@example.com",
			"John Doe", "john@example.com", "",
			"", "",
			99.99, "USD", "pending", "",
			sql.NullTime{}, sql.NullTime{},
		)
		mock.ExpectQuery("SELECT (.+) FROM orders").
			WithArgs(orderID, tenantID).
			WillReturnRows(rows)

		itemRows := sqlmock.NewRows([]string{
			"item_id", "order_id", "product_name", "product_sku",
			"quantity", "unit_price", "total_price", "created_at",
		})
		mock.ExpectQuery("SELECT (.+) FROM order_items").
			WithArgs(orderID).
			WillReturnRows(itemRows)

		order, err := service.GetOrder(orderID, tenantID)

		assert.NoError(t, err)
		assert.NotNil(t, order)
		assert.Equal(t, orderID, order.OrderID)
		assert.Equal(t, tenantID, order.TenantID)
	})

	t.Run("Order not found", func(t *testing.T) {
		mock.ExpectQuery("SELECT (.+) FROM orders").
			WithArgs(orderID, tenantID).
			WillReturnError(sql.ErrNoRows)

		order, err := service.GetOrder(orderID, tenantID)

		assert.NoError(t, err)
		assert.Nil(t, order)
	})
}

func TestListOrders(t *testing.T) {
	db, mock, err := sqlmock.New()
	assert.NoError(t, err)
	defer db.Close()

	service := &OrderService{db: db}

	tenantID := "tenant-123"
	userID := "user-123"

	t.Run("List all orders for tenant", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"order_id", "tenant_id", "created_by", "created_by_email",
			"customer_name", "customer_email", "customer_phone",
			"shipping_address", "billing_address",
			"total_amount", "currency", "status", "notes",
			"created_at", "updated_at",
		}).AddRow(
			uuid.New().String(), tenantID, userID, "user@example.com",
			"John Doe", "john@example.com", "",
			"", "",
			99.99, "USD", "pending", "",
			sql.NullTime{}, sql.NullTime{},
		).AddRow(
			uuid.New().String(), tenantID, userID, "user@example.com",
			"Jane Smith", "jane@example.com", "",
			"", "",
			149.99, "USD", "pending", "",
			sql.NullTime{}, sql.NullTime{},
		)

		mock.ExpectQuery("SELECT (.+) FROM orders").
			WithArgs(tenantID, 50, 0).
			WillReturnRows(rows)

		orders, err := service.ListOrders(tenantID, nil, 50, 0)

		assert.NoError(t, err)
		assert.Len(t, orders, 2)
	})

	t.Run("List orders for specific user", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"order_id", "tenant_id", "created_by", "created_by_email",
			"customer_name", "customer_email", "customer_phone",
			"shipping_address", "billing_address",
			"total_amount", "currency", "status", "notes",
			"created_at", "updated_at",
		}).AddRow(
			uuid.New().String(), tenantID, userID, "user@example.com",
			"John Doe", "john@example.com", "",
			"", "",
			99.99, "USD", "pending", "",
			sql.NullTime{}, sql.NullTime{},
		)

		mock.ExpectQuery("SELECT (.+) FROM orders").
			WithArgs(tenantID, userID, 50, 0).
			WillReturnRows(rows)

		orders, err := service.ListOrders(tenantID, &userID, 50, 0)

		assert.NoError(t, err)
		assert.Len(t, orders, 1)
		assert.Equal(t, userID, orders[0].CreatedBy)
	})
}
