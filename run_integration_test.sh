#!/bin/bash
set -e

echo "=========================================="
echo "  IDaaS Integration Test Runner"
echo "=========================================="
echo ""

# Check Alibaba Cloud credentials
if [ -z "$ALIBABA_CLOUD_ACCESS_KEY_ID" ] || [ -z "$ALIBABA_CLOUD_ACCESS_KEY_SECRET" ]; then
    echo "Error: Alibaba Cloud credentials are not set"
    echo ""
    echo "Export them first:"
    echo "  export ALIBABA_CLOUD_ACCESS_KEY_ID='<your AK>'"
    echo "  export ALIBABA_CLOUD_ACCESS_KEY_SECRET='<your SK>'"
    echo ""
    exit 1
fi

echo "OK: Alibaba Cloud credentials are set"

# Configuration file path
CONFIG_FILE=${1:-${IDAAS_CONFIG_FILE:-"config/integration-config.json"}}

if [ ! -f "$CONFIG_FILE" ]; then
    echo "Error: config file not found"
    echo ""
    echo "Create it first:"
    echo "  1. Copy the template: cp config/integration-config.json.template config/integration-config.json"
    echo "  2. Edit the values:   vim config/integration-config.json"
    echo ""
    exit 1
fi

echo "OK: config file found"
echo ""

echo "=========================================="
echo "  Running integration tests"
echo "=========================================="
echo ""

IDAAS_CONFIG_FILE="$CONFIG_FILE" go test -count=1 -v -tags=integration -run TestIntegration

echo ""
echo "=========================================="
echo "  Integration tests finished"
echo "=========================================="
