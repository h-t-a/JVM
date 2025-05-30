#!/bin/bash

VERSION="$1"
JVM_DIR="$HOME/.jvm"

mkdir -p "$JVM_DIR"

#using Adoptium API for OpenJDK
URL="https://api.adoptium.net/v3/binary/latest/$VERSION/ga/linux/x64/jdk/hotspot/normal/eclipse"

curl -L "$URL" -o "jdk-$VERSION.tar.gz"
tar -xf "jdk-$VERSION.tar.gz" -C "$JVM_DIR"
rm "jdk-$VERSION.tar.gz"
