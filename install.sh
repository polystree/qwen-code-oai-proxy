#!/bin/sh
set -e

REPO="polystree/qwen-code-oai-proxy"
PROJECT_NAME="qwen-code-oai-proxy"
BINARY_NAME="qwen-proxy"

echo "=> Detecting OS and Architecture..."

# OS detection
OS="$(uname -s)"
case "${OS}" in
    Linux*)     OS_NAME="Linux";;
    Darwin*)    OS_NAME="Darwin";;
    *)          echo "Unsupported OS: ${OS}"; exit 1;;
esac

# Arch detection
ARCH="$(uname -m)"
case "${ARCH}" in
    x86_64)     ARCH_NAME="x86_64";;
    amd64)      ARCH_NAME="x86_64";;
    aarch64)    ARCH_NAME="arm64";;
    arm64)      ARCH_NAME="arm64";;
    *)          echo "Unsupported architecture: ${ARCH}"; exit 1;;
esac

TARBALL="${PROJECT_NAME}_${OS_NAME}_${ARCH_NAME}.tar.gz"
DOWNLOAD_URL="https://github.com/${REPO}/releases/latest/download/${TARBALL}"

TEMP_DIR=$(mktemp -d)
cd "$TEMP_DIR"

echo "=> Downloading ${DOWNLOAD_URL}..."
if ! curl -sLf -o "$TARBALL" "$DOWNLOAD_URL"; then
    echo "Error: Failed to download ${DOWNLOAD_URL}"
    echo "Check if a release exists for your platform: ${OS_NAME} ${ARCH_NAME}"
    exit 1
fi

echo "=> Extracting archive..."
tar xzf "$TARBALL"

INSTALL_DIR="/usr/local/bin"
SUDO=""
if [ ! -w "$INSTALL_DIR" ]; then
    echo "=> Sudo required to install to ${INSTALL_DIR}"
    SUDO="sudo"
fi

echo "=> Installing ${BINARY_NAME} to ${INSTALL_DIR}..."
$SUDO mv "${BINARY_NAME}" "${INSTALL_DIR}/"
$SUDO chmod +x "${INSTALL_DIR}/${BINARY_NAME}"

cd - > /dev/null
rm -rf "$TEMP_DIR"

echo "=> Successfully installed ${BINARY_NAME}!"
echo "=> Run '${BINARY_NAME} help' to get started."
