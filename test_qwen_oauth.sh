#!/bin/bash

echo "Testing WITH scope:"
curl -s -X POST https://chat.qwen.ai/api/v1/oauth2/token \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "client_id=f0304373b74a44d2b584a3fb70ca9e56" \
  -d "grant_type=refresh_token" \
  -d "refresh_token=dummy_token_12345" \
  -d "scope=openid profile email model.completion"

echo -e "\n\nTesting WITHOUT scope:"
curl -s -X POST https://chat.qwen.ai/api/v1/oauth2/token \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "client_id=f0304373b74a44d2b584a3fb70ca9e56" \
  -d "grant_type=refresh_token" \
  -d "refresh_token=dummy_token_12345"

echo -e "\n\nTesting with WRONG client_id:"
curl -s -X POST https://chat.qwen.ai/api/v1/oauth2/token \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "client_id=wrong_client_id" \
  -d "grant_type=refresh_token" \
  -d "refresh_token=dummy_token_12345"

