# Jenkins CI/CD Pipeline Setup

This document explains how to set up and configure the Jenkins CI/CD pipeline for the MCP Gateway project.

## Pipeline Overview

The Jenkins pipeline provides comprehensive CI/CD automation with branch-specific behavior:

### Main Branch (Production Pipeline)
- **Triggered**: On every commit to main branch
- **Full Pipeline**: All stages executed including S3 upload and security scanning
- **Code Quality Checks**: Format validation, static analysis, and go vet
- **Comprehensive Testing**: Unit tests, race detection, coverage analysis with 40% minimum threshold
- **Multi-Platform Builds**: Binaries for macOS (Intel/ARM), Linux (AMD64/ARM64), and Windows
- **Artifact Management**: Automated packaging with checksums and build metadata
- **S3 Integration**: Upload binaries and archives to AWS S3 for distribution
- **Security Scanning**: Vulnerability analysis of code and dependencies

### Feature Branches & Pull Requests (Validation Pipeline)
- **Triggered**: On Pull Request creation/updates only
- **Focused Pipeline**: Essential validation without deployment artifacts
- **Code Quality Checks**: Format validation, static analysis, and go vet
- **Comprehensive Testing**: Unit tests, race detection, coverage analysis with 40% minimum threshold
- **Multi-Platform Builds**: Binaries built to verify compilation across platforms
- **No S3 Upload**: Artifacts archived in Jenkins only (faster PR validation)
- **No Security Scanning**: Skipped to keep PR builds fast

## Prerequisites

### Jenkins Requirements

1. **Jenkins Version**: 2.400+ with Pipeline plugin
2. **Required Plugins**:
   - Pipeline
   - AWS Steps Plugin
   - Git Plugin
   - Timestamper Plugin
   - Build Timeout Plugin

### System Requirements

1. **Go**: Version 1.21 or later installed on Jenkins agents
2. **AWS CLI**: For S3 uploads (installed automatically if using AWS Steps plugin)
3. **Git**: For source code checkout

## Setup Instructions

### 1. AWS Configuration

#### Create S3 Bucket
```bash
# Create S3 bucket for artifacts
aws s3 mb s3://your-artifacts-bucket

# Set up bucket policy (optional - for public access to releases)
aws s3api put-bucket-policy --bucket your-artifacts-bucket --policy '{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "PublicReadGetObject",
      "Effect": "Allow",
      "Principal": "*",
      "Action": "s3:GetObject",
      "Resource": "arn:aws:s3:::your-artifacts-bucket/mcp-gateway/latest/*"
    }
  ]
}'
```

#### Configure AWS Credentials in Jenkins
1. Go to "Manage Jenkins" → "Manage Credentials"
2. Add new "AWS Credentials" with ID: `aws-s3-credentials`
3. Provide Access Key ID and Secret Access Key with S3 write permissions

Required IAM permissions:
```json
{
    "Version": "2012-10-17",
    "Statement": [
        {
            "Effect": "Allow",
            "Action": [
                "s3:PutObject",
                "s3:PutObjectAcl",
                "s3:GetObject",
                "s3:DeleteObject"
            ],
            "Resource": "arn:aws:s3:::your-artifacts-bucket/*"
        },
        {
            "Effect": "Allow",
            "Action": [
                "s3:ListBucket"
            ],
            "Resource": "arn:aws:s3:::your-artifacts-bucket"
        }
    ]
}
```

### 2. Jenkins Job Configuration

#### Create New Pipeline Job
1. New Item → Pipeline
2. Configure Git repository URL
3. Set Pipeline script from SCM
4. Point to `Jenkinsfile` in repository root

#### Configure Build Parameters
The pipeline accepts these parameters:

- **S3_BUCKET**: S3 bucket name for artifacts (default: `your-artifacts-bucket`)
- **S3_PREFIX**: S3 prefix/folder (default: `mcp-gateway`)
- **BUILD_ENV**: Environment (`dev`, `staging`, `prod`)
- **BUILD_NUMBER_OVERRIDE**: Custom build number (optional)

#### Configure Triggers
**Main Branch Builds:**
- **GitHub Hook**: Automatic builds on every push to main
- **Fallback Poll**: `H/5 * * * *` (every 5 minutes as backup)

**Pull Request Builds:**
- **GitHub Pull Request Builder**: Configure in Jenkins job settings
- **Trigger Phrase**: "retest this please" (optional for manual retrigger)
- **Auto-trigger**: On PR creation and updates

**Additional Triggers:**
- **Periodic**: `H 2 * * *` (nightly builds on main for health checks)

### 3. Environment Configuration

Update these variables in the Jenkinsfile as needed:

```groovy
environment {
    // AWS Configuration
    AWS_DEFAULT_REGION = 'us-east-1'  // Change to your region
    AWS_CREDENTIALS_ID = 'aws-s3-credentials'
    
    // Version configuration
    MAJOR_VERSION = '1'  // Update for major releases
    MINOR_VERSION = '0'  // Update for minor releases
    PATCH_VERSION = '12' // Update for patches
}
```

## Pipeline Stages

### Core Stages (All Branches)

#### 1. Checkout
- Cleans workspace
- Checks out source code
- Determines git commit hash for versioning

#### 2. Setup Dependencies
- Verifies Go environment
- Downloads and verifies Go modules
- Installs additional development tools

#### 3. Code Quality (Parallel)
- **Format Check**: Ensures code follows Go formatting standards
- **Vet**: Runs `go vet` for static analysis
- **Static Analysis**: Runs `staticcheck` for advanced analysis

#### 4. Test ⚠️ **CRITICAL GATE**
- Runs comprehensive test suite (`make tests`)
- Generates detailed coverage reports with visual formatting
- **Enforces 40% minimum coverage threshold - BUILD FAILS IF BELOW**
- Archives test artifacts and coverage reports

#### 5. Build
- Builds binaries for all supported platforms
- Embeds version information using ldflags
- Verifies all binaries were created successfully

#### 6. Package Artifacts
- Creates release archives (tar.gz for Unix, zip for Windows)
- Generates SHA256 checksums
- Creates build metadata JSON
- Prepares artifacts directory structure

### Main Branch Only Stages

#### 7. Upload to S3 (Main Branch Only)
- Uploads all artifacts to S3 with versioning
- Updates latest release artifacts
- Uploads coverage reports for public access
- Sets appropriate S3 metadata

#### 8. Security Scan (Main Branch Only)
- Runs `gosec` for security vulnerability detection
- Checks dependencies for known vulnerabilities using `nancy`
- Archives security reports

### Summary Stage (All Branches)

#### 9. Build Summary
- Displays comprehensive build results
- Shows branch-specific completion status
- Lists available artifacts and their locations
- Provides next steps based on branch type

## Artifact Structure

### S3 Bucket Layout
```
s3://your-artifacts-bucket/
├── mcp-gateway/
│   ├── builds/
│   │   └── 1.0.12-dev-42-abc1234/
│   │       ├── mcp-gateway-1.0.12-dev-42-abc1234-darwin-amd64.tar.gz
│   │       ├── mcp-gateway-1.0.12-dev-42-abc1234-linux-amd64.tar.gz
│   │       ├── mcp-gateway-1.0.12-dev-42-abc1234-windows-amd64.zip
│   │       ├── binaries/
│   │       ├── checksums.txt
│   │       └── build-info.json
│   └── latest/
│       ├── mcp-gateway-1.0.12-dev-42-abc1234-darwin-amd64
│       ├── mcp-gateway-1.0.12-dev-42-abc1234-linux-amd64
│       ├── mcp-gateway-1.0.12-dev-42-abc1234-windows-amd64.exe
│       └── build-info.json
```

### Build Info Format
```json
{
    "version": "1.0.12-dev-42-abc1234",
    "commit": "abc1234567890abcdef",
    "branch": "main", 
    "buildDate": "2024-01-15 10:30:45",
    "buildEnv": "dev",
    "buildNumber": "42",
    "jenkinsUrl": "https://jenkins.example.com/job/mcp-gateway/42/"
}
```

## Coverage Threshold Enforcement

### Critical Build Gate
The pipeline enforces a **40% minimum code coverage threshold** that applies to all branches:

- **Threshold Check**: After running tests, the pipeline calculates total coverage percentage
- **Build Failure**: If coverage falls below 40%, the build immediately fails
- **Branch Protection**: This prevents merging PRs with insufficient test coverage
- **Clear Messaging**: Detailed coverage reports show exactly which files need more tests

### Coverage Reporting Features
```bash
📊 COVERAGE BY PACKAGE:
========================
📦 github.com/okulis/cosmic-mcp-gateway/pkg/client
   client.go:25: New 78.9%
   client.go:71: createStdioTransport 83.3%

🎯 OVERALL COVERAGE SUMMARY:
=============================
   Total Coverage: 51.4%

🔍 COVERAGE THRESHOLD CHECK:
==============================
   Required Minimum: 40%
   Actual Coverage: 51.4%
   Status: ✅ PASSED - Coverage meets requirements!
```

### What Happens on Coverage Failure
```bash
❌ COVERAGE FAILURE EXAMPLE:
   Required Minimum: 40%
   Actual Coverage: 35.2%
   Status: ❌ FAILED - Coverage below threshold!

⚠️ WARNING: Coverage 35.2% is below the required threshold of 40%
   Please add more tests to improve coverage before merging.
```

### Coverage Artifacts
- **HTML Report**: `coverage.html` for detailed file-by-file analysis
- **Text Summary**: Function-level coverage percentages
- **Metrics File**: Machine-readable coverage data for badges/dashboards
- **S3 Upload**: Coverage reports uploaded to S3 for main branch builds

## Usage Examples

### Manual Build Trigger
```bash
# Trigger build with custom parameters
curl -X POST "https://jenkins.example.com/job/mcp-gateway/buildWithParameters" \
  --user "user:token" \
  --data "S3_BUCKET=my-bucket&BUILD_ENV=prod"
```

### Download Latest Release
```bash
# Download latest Linux binary
wget https://your-artifacts-bucket.s3.amazonaws.com/mcp-gateway/latest/mcp-gateway-*-linux-amd64

# Download latest macOS binary
wget https://your-artifacts-bucket.s3.amazonaws.com/mcp-gateway/latest/mcp-gateway-*-darwin-arm64
```

### Version Information
```bash
# Check version of built binary
./mcp-gateway --version
# Output: mcp-gateway version 1.0.12-dev-42-abc1234 (commit: abc1234, built: 2024-01-15 10:30:45)
```

## Troubleshooting

### Common Issues

1. **Go Version Mismatch**
   - Ensure Jenkins agent has Go 1.21+
   - Update `GO_VERSION` in Jenkinsfile

2. **AWS Permissions**
   - Verify S3 bucket exists and is accessible
   - Check IAM permissions for Jenkins AWS credentials

3. **Test Failures**
   - Review test logs in Jenkins console
   - Check coverage threshold settings
   - Ensure test environment is clean

4. **Build Failures**
   - Verify all platforms are supported
   - Check for missing dependencies
   - Review Go module configuration

### Debug Commands
```bash
# Test pipeline locally
make tests
make build-all
make release

# Check AWS credentials
aws sts get-caller-identity

# Verify S3 access
aws s3 ls s3://your-artifacts-bucket/
```

## Notifications (Optional)

To enable build notifications, uncomment and configure the notification sections in the Jenkinsfile:

### Slack Integration
```groovy
slackSend(
    channel: '#builds',
    color: 'good',
    message: "✅ Build successful: ${env.JOB_NAME} #${env.BUILD_NUMBER}"
)
```

### Email Integration
```groovy
emailext(
    subject: "Build ${env.BUILD_STATUS}: ${env.JOB_NAME} #${env.BUILD_NUMBER}",
    body: "Build ${env.BUILD_STATUS}: ${env.BUILD_URL}",
    to: "team@example.com"
)
```

## Security Considerations

1. **Credentials**: Store all sensitive data in Jenkins credentials
2. **S3 Permissions**: Use least-privilege IAM policies
3. **Build Isolation**: Use separate Jenkins agents for different environments
4. **Artifact Signing**: Consider GPG signing for production releases
5. **Vulnerability Scanning**: Review security scan results regularly

## Customization

### Adding New Platforms
To add support for additional platforms, update the Makefile build targets and corresponding Jenkinsfile sections.

### Custom Test Requirements
Modify the test stage to include additional testing frameworks or requirements specific to your environment.

### Alternative Storage
Replace S3 upload stage with other artifact storage solutions (Artifactory, Nexus, etc.) as needed.