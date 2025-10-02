pipeline {
    agent any
    
    parameters {
        string(name: 'S3_BUCKET', defaultValue: 'your-artifacts-bucket', description: 'S3 bucket for storing build artifacts')
        string(name: 'S3_PREFIX', defaultValue: 'mcp-gateway', description: 'S3 prefix/folder for artifacts')
        choice(name: 'BUILD_ENV', choices: ['dev', 'staging', 'prod'], description: 'Build environment')
        string(name: 'BUILD_NUMBER_OVERRIDE', defaultValue: '', description: 'Override build number (optional)')
    }
    
    triggers {
        // Main branch: Build on every commit
        // Other branches: Only build on PR (configured separately in Jenkins job settings)
        githubPush()
    }
    
    environment {
        // Go environment
        GO_VERSION = '1.21'
        GOPROXY = 'https://proxy.golang.org,direct'
        GOSUMDB = 'sum.golang.org'
        CGO_ENABLED = '0'
        
        // Project specific
        BINARY_NAME = 'mcp-gateway'
        MODULE_NAME = 'github.com/okulis/cosmic-mcp-gateway'
        
        // Version variables
        MAJOR_VERSION = '1'
        MINOR_VERSION = '0'
        PATCH_VERSION = '12'
        BUILD_ENV = "${params.BUILD_ENV}"
        BUILD_NUMBER = "${params.BUILD_NUMBER_OVERRIDE ?: env.BUILD_NUMBER}"
        
        // AWS Configuration (configure these in Jenkins credentials)
        AWS_DEFAULT_REGION = 'us-east-1'
        AWS_CREDENTIALS_ID = 'aws-s3-credentials'
        
        // Computed version
        VERSION = "${MAJOR_VERSION}.${MINOR_VERSION}.${PATCH_VERSION}-${BUILD_ENV}-${BUILD_NUMBER}-${GIT_COMMIT.take(7)}"
        
        // Build directories
        BUILD_DIR = 'build'
        ARTIFACTS_DIR = 'artifacts'
    }
    
    options {
        // Keep builds for 30 days, max 50 builds
        buildDiscarder(logRotator(daysToKeepStr: '30', numToKeepStr: '50'))
        
        // Timeout the build after 30 minutes
        timeout(time: 30, unit: 'MINUTES')
        
        // Add timestamps to console output
        timestamps()
        
        // Skip default checkout
        skipDefaultCheckout(false)
    }
    
    tools {
        go "${GO_VERSION}"
    }
    
    stages {
        stage('Checkout') {
            steps {
                script {
                    // Clean workspace
                    cleanWs()
                    
                    // Checkout code
                    checkout scm
                    
                    // Set git commit for version
                    env.GIT_COMMIT = sh(
                        script: 'git rev-parse HEAD',
                        returnStdout: true
                    ).trim()
                    
                    // Update computed version with actual git commit
                    env.VERSION = "${MAJOR_VERSION}.${MINOR_VERSION}.${PATCH_VERSION}-${BUILD_ENV}-${BUILD_NUMBER}-${env.GIT_COMMIT.take(7)}"
                    
                    echo "Building version: ${env.VERSION}"
                    echo "Git commit: ${env.GIT_COMMIT}"
                }
            }
        }
        
        stage('Setup Dependencies') {
            steps {
                script {
                    echo "Setting up Go environment..."
                    sh '''
                        go version
                        go env
                        
                        # Initialize module and download dependencies
                        make check-mod
                        
                        # Verify dependencies
                        go mod verify
                        
                        # Install any additional tools needed for CI
                        go install golang.org/x/tools/cmd/goimports@latest
                        go install honnef.co/go/tools/cmd/staticcheck@latest
                    '''
                }
            }
        }
        
        stage('Code Quality') {
            parallel {
                stage('Format Check') {
                    steps {
                        script {
                            echo "Checking code formatting..."
                            sh '''
                                # Check if code is properly formatted
                                unformatted=$(gofmt -l .)
                                if [ -n "$unformatted" ]; then
                                    echo "The following files need formatting:"
                                    echo "$unformatted"
                                    exit 1
                                fi
                                
                                # Check imports
                                unformatted_imports=$(goimports -l .)
                                if [ -n "$unformatted_imports" ]; then
                                    echo "The following files have incorrect imports:"
                                    echo "$unformatted_imports"
                                    exit 1
                                fi
                            '''
                        }
                    }
                }
                
                stage('Vet') {
                    steps {
                        script {
                            echo "Running go vet..."
                            sh 'make vet'
                        }
                    }
                }
                
                stage('Static Analysis') {
                    steps {
                        script {
                            echo "Running static analysis..."
                            sh '''
                                # Run staticcheck if available
                                if command -v staticcheck > /dev/null; then
                                    staticcheck ./...
                                else
                                    echo "staticcheck not available, skipping"
                                fi
                            '''
                        }
                    }
                }
            }
        }
        
        stage('Test') {
            steps {
                script {
                    echo "Running comprehensive test suite..."
                    sh '''
                        echo "=================================================="
                        echo "           STARTING TEST EXECUTION               "
                        echo "=================================================="
                        
                        # Run all tests with coverage (make tests already includes coverage reporting)
                        make tests
                        
                        echo ""
                        echo "=================================================="
                        echo "           POST-TEST ANALYSIS                    "
                        echo "=================================================="
                        
                        # Generate additional test report for Jenkins
                        echo "Generating JSON test report for Jenkins..."
                        go test -v -json ./... > test-report.json || true
                        
                        # Process coverage results
                        if [ -f coverage.out ]; then
                            echo ""
                            echo "=== DETAILED COVERAGE ANALYSIS ==="
                            
                            # Generate detailed coverage summary
                            go tool cover -func=coverage.out > coverage-summary.txt
                            
                            # Display full coverage report with highlighting
                            echo ""
                            echo "📊 COVERAGE BY PACKAGE:"
                            echo "========================"
                            go tool cover -func=coverage.out | head -n -1 | while IFS= read -r line; do
                                if echo "$line" | grep -q "\.go:"; then
                                    # File level coverage
                                    echo "   $line"
                                else
                                    # Package level coverage
                                    echo "📦 $line"
                                fi
                            done
                            
                            echo ""
                            echo "🎯 OVERALL COVERAGE SUMMARY:"
                            echo "============================="
                            
                            # Extract and display total coverage with better formatting
                            COVERAGE_LINE=$(go tool cover -func=coverage.out | grep total)
                            COVERAGE=$(echo "$COVERAGE_LINE" | awk '{print $3}' | sed 's/%//')
                            echo "   Total Coverage: $COVERAGE%"
                            echo "   Coverage Status: $COVERAGE_LINE"
                            
                            # Coverage threshold check with clear messaging
                            THRESHOLD=40
                            echo ""
                            echo "🔍 COVERAGE THRESHOLD CHECK:"
                            echo "=============================="
                            echo "   Required Minimum: ${THRESHOLD}%"
                            echo "   Actual Coverage:  ${COVERAGE}%"
                            
                            if (( $(echo "$COVERAGE < $THRESHOLD" | bc -l) )); then
                                echo "   Status: ❌ FAILED - Coverage below threshold!"
                                echo ""
                                echo "⚠️  WARNING: Coverage $COVERAGE% is below the required threshold of $THRESHOLD%"
                                echo "    Please add more tests to improve coverage before merging."
                                exit 1
                            else
                                echo "   Status: ✅ PASSED - Coverage meets requirements!"
                            fi
                            
                            # Generate coverage badge info
                            echo ""
                            echo "📈 COVERAGE METRICS FOR REPORTING:"
                            echo "=================================="
                            echo "COVERAGE_PERCENTAGE=${COVERAGE}" > coverage-metrics.txt
                            echo "COVERAGE_STATUS=PASS" >> coverage-metrics.txt
                            echo "THRESHOLD=${THRESHOLD}" >> coverage-metrics.txt
                            echo "BUILD_NUMBER=${BUILD_NUMBER}" >> coverage-metrics.txt
                            
                        else
                            echo "⚠️  No coverage.out file found - coverage analysis skipped"
                            echo "COVERAGE_STATUS=SKIP" > coverage-metrics.txt
                        fi
                        
                        echo ""
                        echo "=================================================="
                        echo "           TEST EXECUTION COMPLETED              "
                        echo "=================================================="
                    '''
                }
            }
            post {
                always {
                    // Archive test results and coverage reports
                    archiveArtifacts artifacts: 'test-report.json,coverage.out,coverage.html,coverage-summary.txt,coverage-metrics.txt', allowEmptyArchive: true
                    
                    // Publish test results if using XML format
                    // publishTestResults testResultsPattern: 'test-results.xml'
                }
            }
        }
        
        stage('Build') {
            steps {
                script {
                    echo "Building binaries for all platforms..."
                    
                    // Create artifacts directory
                    sh "mkdir -p ${ARTIFACTS_DIR}"
                    
                    // Build for all platforms
                    sh '''
                        # Set build flags with version information
                        export LDFLAGS="-ldflags \"-s -w \
                            -X 'main.Version=${VERSION}' \
                            -X 'main.Commit=${GIT_COMMIT}' \
                            -X 'main.BuildDate=$(date -u '+%Y-%m-%d %H:%M:%S')' \
                            -X 'main.BuildEnv=${BUILD_ENV}'\""
                        
                        echo "Building with LDFLAGS: $LDFLAGS"
                        
                        # Build all platforms
                        make build-all
                        
                        # Verify binaries were created
                        find build/ -name "${BINARY_NAME}*" -type f
                    '''
                }
            }
        }
        
        stage('Package Artifacts') {
            steps {
                script {
                    echo "Creating release packages..."
                    sh '''
                        # Create release archives using make target
                        make release
                        
                        # Copy all release artifacts to artifacts directory
                        cp -r build/releases/* ${ARTIFACTS_DIR}/
                        
                        # Also copy individual binaries for direct access
                        mkdir -p ${ARTIFACTS_DIR}/binaries
                        
                        # Copy individual binaries with version suffix
                        cp build/darwin-amd64/${BINARY_NAME} ${ARTIFACTS_DIR}/binaries/${BINARY_NAME}-${VERSION}-darwin-amd64
                        cp build/darwin-arm64/${BINARY_NAME} ${ARTIFACTS_DIR}/binaries/${BINARY_NAME}-${VERSION}-darwin-arm64
                        cp build/linux-amd64/${BINARY_NAME} ${ARTIFACTS_DIR}/binaries/${BINARY_NAME}-${VERSION}-linux-amd64
                        cp build/linux-arm64/${BINARY_NAME} ${ARTIFACTS_DIR}/binaries/${BINARY_NAME}-${VERSION}-linux-arm64
                        cp build/windows-amd64/${BINARY_NAME}.exe ${ARTIFACTS_DIR}/binaries/${BINARY_NAME}-${VERSION}-windows-amd64.exe
                        
                        # Create checksums
                        cd ${ARTIFACTS_DIR}
                        find . -type f \( -name "*.tar.gz" -o -name "*.zip" \) -exec sha256sum {} \; > checksums.txt
                        find binaries/ -type f -exec sha256sum {} \; >> checksums.txt
                        
                        # Create build info file
                        cat > build-info.json << EOF
{
    "version": "${VERSION}",
    "commit": "${GIT_COMMIT}",
    "branch": "${GIT_BRANCH}",
    "buildDate": "$(date -u '+%Y-%m-%d %H:%M:%S')",
    "buildEnv": "${BUILD_ENV}",
    "buildNumber": "${BUILD_NUMBER}",
    "jenkinsUrl": "${BUILD_URL}"
}
EOF
                        
                        echo "Artifacts created:"
                        find . -type f | sort
                    '''
                }
            }
        }
        
        stage('Upload to S3') {
            when {
                // Only upload artifacts for main branch builds
                branch 'main'
            }
            steps {
                script {
                    echo "🚀 Uploading artifacts to S3 (main branch build)..."
                    
                    withAWS(credentials: "${AWS_CREDENTIALS_ID}", region: "${AWS_DEFAULT_REGION}") {
                        sh '''
                            echo "=================================================="
                            echo "           S3 ARTIFACT UPLOAD (MAIN BRANCH)     "
                            echo "=================================================="
                            
                            # Upload versioned build artifacts
                            echo "📦 Uploading versioned artifacts..."
                            aws s3 cp ${ARTIFACTS_DIR}/ s3://${S3_BUCKET}/${S3_PREFIX}/builds/${VERSION}/ \
                                --recursive \
                                --metadata version=${VERSION},commit=${GIT_COMMIT},branch=${GIT_BRANCH},buildEnv=${BUILD_ENV}
                            
                            # Upload latest binaries (main branch only)
                            echo "🔄 Updating latest release artifacts..."
                            aws s3 cp ${ARTIFACTS_DIR}/binaries/ s3://${S3_BUCKET}/${S3_PREFIX}/latest/ \
                                --recursive \
                                --metadata version=${VERSION},commit=${GIT_COMMIT}
                            
                            # Update latest version info
                            aws s3 cp ${ARTIFACTS_DIR}/build-info.json s3://${S3_BUCKET}/${S3_PREFIX}/latest/build-info.json \
                                --metadata version=${VERSION},commit=${GIT_COMMIT}
                            
                            # Upload coverage reports for main branch
                            if [ -f coverage.html ]; then
                                echo "📊 Uploading coverage reports..."
                                aws s3 cp coverage.html s3://${S3_BUCKET}/${S3_PREFIX}/builds/${VERSION}/coverage.html \
                                    --metadata version=${VERSION},commit=${GIT_COMMIT}
                                aws s3 cp coverage.html s3://${S3_BUCKET}/${S3_PREFIX}/latest/coverage.html \
                                    --metadata version=${VERSION},commit=${GIT_COMMIT}
                            fi
                            
                            echo ""
                            echo "✅ Artifacts successfully uploaded to:"
                            echo "   📁 Versioned: s3://${S3_BUCKET}/${S3_PREFIX}/builds/${VERSION}/"
                            echo "   🔗 Latest:    s3://${S3_BUCKET}/${S3_PREFIX}/latest/"
                            echo ""
                            echo "🌐 Public access URLs (if bucket is public):"
                            echo "   https://${S3_BUCKET}.s3.amazonaws.com/${S3_PREFIX}/latest/"
                        '''
                    }
                }
            }
        }
        
        stage('Security Scan') {
            when {
                // Only run security scans on main branch to keep PR builds fast
                branch 'main'
            }
            steps {
                script {
                    echo "Running security scans..."
                    sh '''
                        # Install gosec if not available
                        if ! command -v gosec > /dev/null; then
                            go install github.com/securecodewarrior/gosec/v2/cmd/gosec@latest
                        fi
                        
                        # Run security scan
                        gosec -fmt json -out gosec-report.json ./... || true
                        
                        # Install nancy for dependency vulnerability checking
                        if ! command -v nancy > /dev/null; then
                            go install github.com/sonatypecommunity/nancy@latest
                        fi
                        
                        # Check for vulnerable dependencies
                        go list -json -deps ./... | nancy sleuth || true
                    '''
                }
            }
            post {
                always {
                    archiveArtifacts artifacts: 'gosec-report.json', allowEmptyArchive: true
                }
            }
        }
        
        stage('Build Summary') {
            steps {
                script {
                    echo '''
                    ================================================== 
                           BUILD SUMMARY                           
                    ==================================================
                    '''
                    
                    def branchName = env.GIT_BRANCH ?: 'unknown'
                    def isMainBranch = branchName == 'main'
                    def isPRBuild = env.CHANGE_ID != null
                    
                    echo "🏗️  Build Type: ${isPRBuild ? 'Pull Request' : 'Branch Commit'}"
                    echo "🌿 Branch: ${branchName}"
                    echo "📦 Version: ${env.VERSION}"
                    echo "🔗 Commit: ${env.GIT_COMMIT}"
                    
                    if (isMainBranch) {
                        echo """
                        ✅ MAIN BRANCH BUILD COMPLETED:
                        ================================
                        • ✓ Tests passed with coverage check (≥40%)
                        • ✓ Multi-platform binaries built
                        • ✓ Artifacts packaged and uploaded to S3
                        • ✓ Security scan completed
                        • ✓ Build artifacts archived in Jenkins
                        
                        📦 S3 Artifacts Available At:
                        • Versioned: s3://${params.S3_BUCKET}/${params.S3_PREFIX}/builds/${env.VERSION}/
                        • Latest: s3://${params.S3_BUCKET}/${params.S3_PREFIX}/latest/
                        """
                    } else {
                        echo """
                        ✅ ${isPRBuild ? 'PR' : 'FEATURE BRANCH'} BUILD COMPLETED:
                        ================================
                        • ✓ Tests passed with coverage check (≥40%)
                        • ✓ Multi-platform binaries built successfully
                        • ✓ Build artifacts archived in Jenkins
                        • ℹ️  No S3 upload (main branch only)
                        • ℹ️  No security scan (main branch only)
                        
                        🔄 Ready for merge to main branch
                        """
                    }
                    
                    echo "=================================================="
                }
            }
        }
    }
    
    post {
        always {
            script {
                echo "Pipeline completed for version: ${env.VERSION}"
                
                // Archive all build artifacts
                archiveArtifacts artifacts: 'artifacts/**/*', allowEmptyArchive: true
                
                // Clean up workspace but keep artifacts
                sh '''
                    # Clean up build directory but keep artifacts
                    rm -rf build/
                    rm -rf vendor/
                    rm -f coverage.out coverage.html coverage-summary.txt
                '''
            }
        }
        
        success {
            script {
                def branchName = env.GIT_BRANCH ?: 'unknown'
                def isMainBranch = branchName == 'main'
                def isPRBuild = env.CHANGE_ID != null
                
                if (isMainBranch) {
                    echo "✅ MAIN BRANCH BUILD SUCCESSFUL: ${env.VERSION}"
                    echo "🚀 Artifacts available in S3 and ready for deployment"
                } else if (isPRBuild) {
                    echo "✅ PR BUILD SUCCESSFUL: ${env.VERSION}"
                    echo "🔄 Ready for code review and merge to main"
                } else {
                    echo "✅ FEATURE BRANCH BUILD SUCCESSFUL: ${env.VERSION}"
                    echo "🌿 Branch ${branchName} is ready for PR creation"
                }
                
                // Send notification (configure based on your notification system)
                // def message = isMainBranch ? 
                //     "✅ Main branch build successful - artifacts uploaded to S3" :
                //     "✅ ${isPRBuild ? 'PR' : 'Branch'} build successful - ready for merge"
                // slackSend(
                //     channel: '#builds',
                //     color: 'good',
                //     message: "${message}: ${env.JOB_NAME} #${env.BUILD_NUMBER} - Version: ${env.VERSION}"
                // )
            }
        }
        
        failure {
            script {
                def branchName = env.GIT_BRANCH ?: 'unknown'
                def isMainBranch = branchName == 'main'
                def isPRBuild = env.CHANGE_ID != null
                
                if (isMainBranch) {
                    echo "❌ MAIN BRANCH BUILD FAILED: ${env.VERSION}"
                    echo "🚨 URGENT: Main branch is broken - immediate attention required!"
                } else if (isPRBuild) {
                    echo "❌ PR BUILD FAILED: ${env.VERSION}"
                    echo "🛑 PR cannot be merged - fix issues before requesting review"
                } else {
                    echo "❌ FEATURE BRANCH BUILD FAILED: ${env.VERSION}"
                    echo "🔧 Fix issues before creating PR"
                }
                
                echo "📋 Common failure causes:"
                echo "   • Coverage below 40% threshold"
                echo "   • Test failures"
                echo "   • Build compilation errors"
                echo "   • Code quality issues"
                
                // Send notification (configure based on your notification system)  
                // def urgency = isMainBranch ? "🚨 URGENT" : "⚠️"
                // slackSend(
                //     channel: '#builds',
                //     color: 'danger',
                //     message: "${urgency} Build failed: ${env.JOB_NAME} #${env.BUILD_NUMBER} - ${branchName}\nVersion: ${env.VERSION}\nLog: ${env.BUILD_URL}"
                // )
            }
        }
        
        unstable {
            script {
                echo "⚠️ Build unstable for version: ${env.VERSION}"
            }
        }
    }
}