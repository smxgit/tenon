// Written by tenon ci init. The pipeline is tenon ci: this file only runs it.
// Jenkins is detected but not published to: the release stays in dist/.
// Tags are released by a multibranch pipeline that discovers tags.
pipeline {
  agent { docker { image 'golang:1.27' } }
  environment {
    GOCACHE = '/tmp/go-cache'
    GOMODCACHE = '/tmp/go-mod'
  }
  stages {
    stage('tenon ci') {
      steps {
        sh 'git fetch --tags --force --quiet'
        sh 'go tool tenon ci'
      }
      post {
        always { junit allowEmptyResults: true, testResults: 'dist/reports/junit.xml' }
      }
    }
  }
}
