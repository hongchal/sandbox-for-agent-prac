# Agent Sandbox Runtime Image
# This image runs inside sandbox pods where agents execute commands.
# It contains common development tools so agents can build, test, and run code.

FROM ubuntu:22.04

# Avoid interactive prompts during package installation
ENV DEBIAN_FRONTEND=noninteractive

# Install system packages
RUN apt-get update && apt-get install -y --no-install-recommends \
    # Core utilities
    ca-certificates \
    curl \
    wget \
    git \
    # Text processing
    grep \
    sed \
    jq \
    # Build tools
    build-essential \
    # Python
    python3 \
    python3-pip \
    python3-venv \
    # Networking
    net-tools \
    openssh-client \
    && rm -rf /var/lib/apt/lists/*

# Install Node.js 20 LTS
RUN curl -fsSL https://deb.nodesource.com/setup_20.x | bash - \
    && apt-get install -y nodejs \
    && rm -rf /var/lib/apt/lists/*

# Create workspace directory (agent's working directory)
RUN mkdir -p /workspace
WORKDIR /workspace

# Set up git defaults (agents will use git)
RUN git config --global init.defaultBranch main \
    && git config --global user.email "agent@sandbox.local" \
    && git config --global user.name "Sandbox Agent"

# Keep the container alive so the API server can exec commands into it
CMD ["sleep", "infinity"]
