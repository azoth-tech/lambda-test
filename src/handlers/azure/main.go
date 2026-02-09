package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"ecommerce-order-api/core"
)

// AuthClaims represents authentication claims from OIDC token
type AuthClaims struct {
	TenantID string `json:"tenant_id"`
	UserID   string `json:"sub"`
	Email    string `json:"email"`
}

// Response represents the API response
type Response struct {
	Message  string           `json:"message,omitempty"`
	Order    *core.Order      `json:"order,omitempty"`
	Orders   []core.Order     `json:"orders,omitempty"`
	Count    int              `json:"count,omitempty"`
	Error    string           `json:"error,omitempty"`
	Comment  *core.OrderComment `json:"comment,omitempty"`
	Comments []core.OrderComment `json:"comments,omitempty"`
}

var orderService *core.OrderService

// init initializes the order service
func init() {
	dbConfig := core.DBConfig{
		Host:     os.Getenv("DB_HOST"),
		Port:     getEnvInt("DB_PORT", 5432),
		Database: os.Getenv("DB_NAME"),
		User:     os.Getenv("DB_USER"),
		Password: os.Getenv("DB_PASSWORD"),
	}

	var err error
	orderService, err = core.NewOrderService(dbConfig)
	if err != nil {
		panic(fmt.Sprintf("Failed to initialize order service: %v", err))
	}
}

// OrderHandler is the main HTTP handler for Azure Functions
func OrderHandler(w http.ResponseWriter, r *http.Request) {
	// Enable CORS
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	// Handle preflight
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Extract authentication claims from Authorization header
	claims, err := extractAuthClaims(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, Response{Error: err.Error()})
		return
	}

	// Parse path
	path := r.URL.Path
	method := r.Method
	orderID, hasOrderID := extractOrderIDAndCheck(path)
	isCommentsPath := strings.HasSuffix(path, "/comments")

	// Route based on method and path
	switch method {
	case "POST":
		if path == "/api/orders" || path == "/orders" {
			handleCreateOrder(w, r, claims)
		} else if hasOrderID && isCommentsPath {
			handleAddComment(w, orderID, r, claims)
		}
	case "GET":
		if hasOrderID && isCommentsPath {
			handleGetOrderComments(w, orderID, claims)
		} else if hasOrderID {
			handleGetOrder(w, orderID, claims)
		} else {
			handleListOrders(w, r, claims)
		}
	case "PUT":
		if hasOrderID {
			handleUpdateOrder(w, orderID, r, claims)
		}
	default:
		writeJSON(w, http.StatusNotFound, Response{Error: "Not Found"})
	}
}

// extractOrderIDAndCheck extracts order_id from path
func extractOrderIDAndCheck(path string) (string, bool) {
	// Remove /api/ prefix if present
	path = strings.TrimPrefix(path, "/api/")
	
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 2 && parts[0] == "orders" {
		orderID := parts[1]
		if len(orderID) == 36 {
			return orderID, true
		}
	}
	return "", false
}

// extractAuthClaims extracts claims from JWT token (OIDC compliant)
func extractAuthClaims(r *http.Request) (AuthClaims, error) {
	// Get Authorization header
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return AuthClaims{}, fmt.Errorf("missing Authorization header")
	}

	// Extract Bearer token
	token := strings.TrimPrefix(authHeader, "Bearer ")
	if token == authHeader {
		return AuthClaims{}, fmt.Errorf("invalid Authorization header format")
	}

	// Parse JWT claims
	claims, err := parseJWTClaims(token)
	if err != nil {
		return AuthClaims{}, fmt.Errorf("invalid token: %w", err)
	}

	// Validate required claims
	if claims.TenantID == "" {
		return AuthClaims{}, fmt.Errorf("missing tenant_id in token claims")
	}
	if claims.UserID == "" {
		return AuthClaims{}, fmt.Errorf("missing sub (user_id) in token claims")
	}

	return claims, nil
}

// parseJWTClaims parses the payload from a JWT token
func parseJWTClaims(token string) (AuthClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return AuthClaims{}, fmt.Errorf("invalid JWT format")
	}

	// Decode payload (base64url)
	payload, err := base64URLDecode(parts[1])
	if err != nil {
		return AuthClaims{}, fmt.Errorf("failed to decode token payload: %w", err)
	}

	var claims AuthClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return AuthClaims{}, fmt.Errorf("failed to parse token claims: %w", err)
	}

	return claims, nil
}

// base64URLDecode decodes base64url encoded string
func base64URLDecode(s string) ([]byte, error) {
	switch len(s) % 4 {
	case 2:
		s += "=="
	case 3:
		s += "="
	}
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	return base64.StdEncoding.DecodeString(s)
}

// handleCreateOrder handles order creation
func handleCreateOrder(w http.ResponseWriter, r *http.Request, claims AuthClaims) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Failed to read request body"})
		return
	}
	defer r.Body.Close()

	var req core.CreateOrderRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Invalid request body"})
		return
	}

	order, err := orderService.CreateOrder(claims.TenantID, claims.UserID, req, claims.Email)
	if err != nil {
		if isValidationError(err) {
			writeJSON(w, http.StatusBadRequest, Response{Error: err.Error()})
		} else {
			fmt.Printf("Error creating order: %v\n", err)
			writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to create order"})
		}
		return
	}

	writeJSON(w, http.StatusCreated, Response{
		Message: "Order created successfully",
		Order:   order,
	})
}

// handleGetOrder handles getting a single order
func handleGetOrder(w http.ResponseWriter, orderID string, claims AuthClaims) {
	order, err := orderService.GetOrder(orderID, claims.TenantID)
	if err != nil {
		fmt.Printf("Error getting order: %v\n", err)
		writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to retrieve order"})
		return
	}

	if order == nil {
		writeJSON(w, http.StatusNotFound, Response{Error: "Order not found"})
		return
	}

	writeJSON(w, http.StatusOK, Response{Order: order})
}

// handleListOrders handles listing orders
func handleListOrders(w http.ResponseWriter, r *http.Request, claims AuthClaims) {
	query := r.URL.Query()
	limit := getQueryInt(query, "limit", 50)
	offset := getQueryInt(query, "offset", 0)
	myOrders := query.Get("my_orders") == "true"

	if limit > 100 {
		limit = 100
	}

	var userID *string
	if myOrders {
		userID = &claims.UserID
	}

	orders, err := orderService.ListOrders(claims.TenantID, userID, limit, offset)
	if err != nil {
		fmt.Printf("Error listing orders: %v\n", err)
		writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to list orders"})
		return
	}

	if orders == nil {
		orders = []core.Order{}
	}

	writeJSON(w, http.StatusOK, Response{
		Orders: orders,
		Count:  len(orders),
	})
}

// handleUpdateOrder handles updating an order
func handleUpdateOrder(w http.ResponseWriter, orderID string, r *http.Request, claims AuthClaims) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Failed to read request body"})
		return
	}
	defer r.Body.Close()

	var req core.UpdateOrderRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Invalid request body"})
		return
	}

	order, err := orderService.UpdateOrder(orderID, claims.TenantID, req)
	if err != nil {
		if isValidationError(err) {
			writeJSON(w, http.StatusBadRequest, Response{Error: err.Error()})
		} else {
			fmt.Printf("Error updating order: %v\n", err)
			writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to update order"})
		}
		return
	}

	if order == nil {
		writeJSON(w, http.StatusNotFound, Response{Error: "Order not found"})
		return
	}

	writeJSON(w, http.StatusOK, Response{
		Message: "Order updated successfully",
		Order:   order,
	})
}

// handleAddComment handles adding a comment to an order
func handleAddComment(w http.ResponseWriter, orderID string, r *http.Request, claims AuthClaims) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Failed to read request body"})
		return
	}
	defer r.Body.Close()

	var req core.AddCommentRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "Invalid request body"})
		return
	}

	comment, err := orderService.AddComment(orderID, claims.TenantID, claims.UserID, claims.Email, req)
	if err != nil {
		if isValidationError(err) {
			writeJSON(w, http.StatusBadRequest, Response{Error: err.Error()})
		} else {
			fmt.Printf("Error adding comment: %v\n", err)
			writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to add comment"})
		}
		return
	}

	if comment == nil {
		writeJSON(w, http.StatusNotFound, Response{Error: "Order not found"})
		return
	}

	writeJSON(w, http.StatusCreated, Response{
		Message: "Comment added successfully",
		Comment: comment,
	})
}

// handleGetOrderComments handles getting comments for an order
func handleGetOrderComments(w http.ResponseWriter, orderID string, claims AuthClaims) {
	comments, err := orderService.GetOrderComments(orderID, claims.TenantID)
	if err != nil {
		fmt.Printf("Error getting comments: %v\n", err)
		writeJSON(w, http.StatusInternalServerError, Response{Error: "Failed to retrieve comments"})
		return
	}

	if comments == nil {
		comments = []core.OrderComment{}
	}

	writeJSON(w, http.StatusOK, Response{
		Comments: comments,
		Count:    len(comments),
	})
}

// Helper functions
func writeJSON(w http.ResponseWriter, statusCode int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(data)
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func getQueryInt(query map[string][]string, key string, defaultValue int) int {
	if values, ok := query[key]; ok && len(values) > 0 {
		if intValue, err := strconv.Atoi(values[0]); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func isValidationError(err error) bool {
	errMsg := err.Error()
	return strings.Contains(errMsg, "required") || strings.Contains(errMsg, "must be")
}

func main() {
	http.HandleFunc("/api/orders", OrderHandler)
	http.HandleFunc("/api/orders/", OrderHandler)

	port := os.Getenv("FUNCTIONS_CUSTOMHANDLER_PORT")
	if port == "" {
		port = "8080"
	}

	fmt.Printf("Starting Azure Functions handler on port %s\n", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		panic(err)
	}
}
