#!/bin/bash
# AWS Lambda Deployment Script for Go

set -e

echo "========================================="
echo "Deploying E-Commerce Order API to AWS (Go)"
echo "========================================="

# Configuration
STACK_NAME="ecommerce-order-api"
REGION="us-east-1"

# Check if required tools are installed
command -v sam >/dev/null 2>&1 || { echo "AWS SAM CLI is required but not installed. Aborting." >&2; exit 1; }
command -v aws >/dev/null 2>&1 || { echo "AWS CLI is required but not installed. Aborting." >&2; exit 1; }
command -v go >/dev/null 2>&1 || { echo "Go is required but not installed. Aborting." >&2; exit 1; }

# Check if parameters are provided
if [ -z "$DB_HOST" ] || [ -z "$DB_USER" ] || [ -z "$DB_PASSWORD" ] || [ -z "$COGNITO_USER_POOL_ARN" ]; then
    echo "Error: Required environment variables are not set."
    echo ""
    echo "Please set the following environment variables:"
    echo "  export DB_HOST=your-db-host"
    echo "  export DB_USER=your-db-user"
    echo "  export DB_PASSWORD=your-db-password"
    echo "  export COGNITO_USER_POOL_ARN=arn:aws:cognito-idp:region:account:userpool/pool-id"
    echo ""
    exit 1
fi

# Set defaults for optional parameters
DB_NAME="${DB_NAME:-ecommerce}"

echo ""
echo "Configuration:"
echo "  Stack Name: $STACK_NAME"
echo "  Region: $REGION"
echo "  Database Host: $DB_HOST"
echo "  Database Name: $DB_NAME"
echo ""

# Install Go dependencies
echo "Installing Go dependencies..."
go mod download
go mod tidy

# Build Lambda binary
echo "Building Lambda function for ARM64..."
cd handlers/aws
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go
cd ../..

echo "Build complete: handlers/aws/bootstrap"

# Build SAM application
echo "Building SAM application..."
cd aws
sam build

# Deploy
echo "Deploying to AWS..."
sam deploy \
  --stack-name $STACK_NAME \
  --region $REGION \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides \
    DBHost=$DB_HOST \
    DBName=$DB_NAME \
    DBUser=$DB_USER \
    DBPassword=$DB_PASSWORD \
    CognitoUserPoolArn=$COGNITO_USER_POOL_ARN \
  --no-confirm-changeset \
  --no-fail-on-empty-changeset

# Get outputs
echo ""
echo "========================================="
echo "Deployment Complete!"
echo "========================================="
echo ""

API_URL=$(aws cloudformation describe-stacks \
  --stack-name $STACK_NAME \
  --region $REGION \
  --query 'Stacks[0].Outputs[?OutputKey==`OrderApiUrl`].OutputValue' \
  --output text)

FUNCTION_ARN=$(aws cloudformation describe-stacks \
  --stack-name $STACK_NAME \
  --region $REGION \
  --query 'Stacks[0].Outputs[?OutputKey==`OrderFunctionArn`].OutputValue' \
  --output text)

echo "API Endpoint: $API_URL"
echo "Lambda Function ARN: $FUNCTION_ARN"
echo ""
echo "Test your API:"
echo "  # Get a Cognito token first"
echo "  TOKEN=\$(aws cognito-idp initiate-auth \\"
echo "    --auth-flow USER_PASSWORD_AUTH \\"
echo "    --client-id <your-client-id> \\"
echo "    --auth-parameters USERNAME=user@example.com,PASSWORD=YourPassword123! \\"
echo "    --query 'AuthenticationResult.IdToken' --output text)"
echo ""
echo "  # Create an order"
echo "  curl -X POST $API_URL/orders \\"
echo "    -H \"Authorization: Bearer \$TOKEN\" \\"
echo "    -H \"Content-Type: application/json\" \\"
echo "    -d @test_order.json"
echo ""
