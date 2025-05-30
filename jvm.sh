#!/bin/bash

JVM_DIR="$HOME/.jvm"
JVMRC_FILE=".jvmrc"

ensure_jdk_installed() {
  VERSION="$1"
  if [ ! -d "$JVM_DIR/jdk-$VERSION" ]; then
    echo "JDK $VERSION not found. Installing..."
    ./install.sh "$VERSION" || exit 1
  fi
}

use_jdk() {
  VERSION="$1"
  ensure_jdk_installed "$VERSION"
  export JAVA_HOME="$JVM_DIR/jdk-$VERSION"
  export PATH="$JAVA_HOME/bin:$PATH"
  echo "Now using Java v$VERSION"
}

if [ "$1" == "use" ]; then
  use_jdk "$2"
elif [ "$1" == "install" ]; then
  ./install.sh "$2"
else
  echo "Usage: jvm [use|install] <version>"
fi
