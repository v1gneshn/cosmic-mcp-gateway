#!/bin/bash
# Environment-aware version increment script

set -e

echo "=== Incrementing version for environment: $BUILD_ENV ==="

# Git configuration
git config --local user.email "saurabh@okulis.ai"
git config --local user.name "saurabh"

if [ "$BUILD_ENV" = "prod" ]; then
    echo "=== Production Environment - Incrementing version-gateway.txt ==="
    
    # Read current version
    if [ ! -f "version-gateway.txt" ]; then
        echo "ERROR: version-gateway.txt not found"
        exit 1
    fi
    
    CURRENT_VERSION=$(cat version-gateway.txt | tr -d '\n')
    echo "Current production version: $CURRENT_VERSION"
    
    # Validate version format (X.Y.Z)
    if ! [[ $CURRENT_VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        echo "ERROR: Invalid version format: $CURRENT_VERSION"
        echo "Expected format: X.Y.Z (e.g., 1.0.0)"
        exit 1
    fi
    
    # Split version into parts
    IFS='.' read -r MAJOR MINOR PATCH <<< "$CURRENT_VERSION"
    
    # Increment patch version
    PATCH=$((PATCH + 1))
    
    # Create new version
    NEW_VERSION="$MAJOR.$MINOR.$PATCH"
    echo "New production version: $NEW_VERSION"
    
    # Update version-gateway.txt
    printf "%s" "$NEW_VERSION" > version-gateway.txt
    echo "SUCCESS: Updated version-gateway.txt to $NEW_VERSION"
    
    # Commit and push changes
    git add version-gateway.txt
    git commit -m "Bump production version to $NEW_VERSION after successful build" || echo "No changes to commit"
    
elif [ "$BUILD_ENV" = "dev" ]; then
    echo "=== Development Environment - Incrementing pre-release.txt ==="
    
    # Read current pre-release version
    if [ ! -f "pre-release.txt" ]; then
        echo "ERROR: pre-release.txt not found"
        exit 1
    fi
    
    CURRENT_PRERELEASE=$(cat pre-release.txt | tr -d '\n')
    echo "Current dev pre-release: $CURRENT_PRERELEASE"
    
    # Increment pre-release number (handle octal issues)
    NEW_PRERELEASE=$(printf "%02d" $((10#$CURRENT_PRERELEASE + 1)))
    echo "New dev pre-release: $NEW_PRERELEASE"
    
    # Update pre-release.txt
    printf "%s" "$NEW_PRERELEASE" > pre-release.txt
    echo "SUCCESS: Updated pre-release.txt to $NEW_PRERELEASE"
    
    # Commit and push changes
    git add pre-release.txt
    git commit -m "Bump dev pre-release to $NEW_PRERELEASE after successful build" || echo "No changes to commit"
    
elif [ "$BUILD_ENV" = "stage" ]; then
    echo "=== Stage Environment - Using existing pre-release.txt (no increment) ==="
    
    # Read current pre-release version for logging
    if [ ! -f "pre-release.txt" ]; then
        echo "ERROR: pre-release.txt not found"
        exit 1
    fi
    
    CURRENT_PRERELEASE=$(cat pre-release.txt | tr -d '\n')
    echo "Using stage pre-release: $CURRENT_PRERELEASE"
    echo "SUCCESS: Stage build completed, no version increment needed"
    
    # No commit needed for stage
    exit 0
    
else
    echo "ERROR: Unknown environment: $BUILD_ENV"
    exit 1
fi

# Push to repository using GitHub API (only for prod and dev)
echo "Updating repository using GitHub API..."
echo "Using token: ${GIT_PASSWORD:0:10}..." # Show first 10 chars for debugging

# Determine which file to update based on environment
if [ "$BUILD_ENV" = "prod" ]; then
    FILE_PATH="version-gateway.txt"
    NEW_CONTENT="$NEW_VERSION"
    COMMIT_MESSAGE="Bump production version to $NEW_VERSION after successful build"
elif [ "$BUILD_ENV" = "dev" ]; then
    FILE_PATH="pre-release.txt"
    NEW_CONTENT="$NEW_PRERELEASE"
    COMMIT_MESSAGE="Bump dev pre-release to $NEW_PRERELEASE after successful build"
else
    echo "ERROR: Unknown environment for API update: $BUILD_ENV"
    exit 1
fi

# Get the current file SHA from GitHub API
echo "Getting current file SHA for $FILE_PATH..."
CURRENT_SHA_RESPONSE=$(curl -s -H "Authorization: Bearer $GIT_PASSWORD" \
    "https://api.github.com/repos/okulis-ai/cosmic-mcp-gateway/contents/$FILE_PATH?ref=main")

CURRENT_SHA=$(echo "$CURRENT_SHA_RESPONSE" | jq -r '.sha')

if [ -z "$CURRENT_SHA" ] || [ "$CURRENT_SHA" = "null" ]; then
    echo "ERROR: Could not get current file SHA for $FILE_PATH"
    echo "Response: $CURRENT_SHA_RESPONSE"
    exit 1
fi

echo "Current file SHA: $CURRENT_SHA"

# Encode the new content in base64
NEW_CONTENT_B64=$(echo -n "$NEW_CONTENT" | base64)
echo "New content (base64): $NEW_CONTENT_B64"

# Update the file using GitHub API
echo "Updating $FILE_PATH via GitHub API..."
API_RESPONSE=$(curl -s -X PUT \
    -H "Authorization: Bearer $GIT_PASSWORD" \
    -H "Content-Type: application/json" \
    -d "{
        \"message\": \"$COMMIT_MESSAGE\",
        \"content\": \"$NEW_CONTENT_B64\",
        \"sha\": \"$CURRENT_SHA\",
        \"branch\": \"main\",
        \"committer\": {
            \"name\": \"saurabh\",
            \"email\": \"saurabh@okulis.ai\"
        }
    }" \
    "https://api.github.com/repos/okulis-ai/cosmic-mcp-gateway/contents/$FILE_PATH")

# Check if the API call was successful
NEW_SHA=$(echo "$API_RESPONSE" | jq -r '.content.sha')
if [ -n "$NEW_SHA" ] && [ "$NEW_SHA" != "null" ]; then
    echo "SUCCESS: File $FILE_PATH updated via GitHub API!"
    echo "New commit SHA: $NEW_SHA"
else
    echo "ERROR: GitHub API update failed for $FILE_PATH"
    echo "Response: $API_RESPONSE"
    exit 1
fi

echo "SUCCESS: Version incremented and committed via GitHub API!"