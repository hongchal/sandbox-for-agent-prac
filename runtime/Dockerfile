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
    sudo \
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
    # Process management
    procps \
    && rm -rf /var/lib/apt/lists/*

# Install Node.js 20 LTS
RUN curl -fsSL https://deb.nodesource.com/setup_20.x | bash - \
    && apt-get install -y nodejs \
    && rm -rf /var/lib/apt/lists/*

# Document skill dependencies (LibreOffice for format conversion, Poppler for PDF→images)
RUN apt-get update && apt-get install -y --no-install-recommends \
    libreoffice-writer \
    libreoffice-calc \
    libreoffice-impress \
    poppler-utils \
    && rm -rf /var/lib/apt/lists/*

# Python document libraries (used by pptx, docx, pdf, xlsx skills)
RUN pip3 install --no-cache-dir \
    "markitdown[pptx,docx,xlsx,pdf]" \
    python-pptx \
    python-docx \
    openpyxl \
    reportlab \
    PyPDF2 \
    Pillow

# Node.js document libraries (pptxgenjs for creating presentations from scratch)
RUN npm install -g pptxgenjs

# Create sandbox user (UID 1000) with full sudo access (no password)
# The sandbox itself is the isolation boundary — inside it, the agent needs full control
RUN groupadd -g 1000 sandbox \
    && useradd -m -u 1000 -g sandbox -s /bin/bash sandbox \
    && echo "sandbox ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/sandbox \
    && chmod 0440 /etc/sudoers.d/sandbox

# Create workspace directory (agent's working directory)
RUN mkdir -p /workspace && chown sandbox:sandbox /workspace
WORKDIR /workspace

# Set up git defaults (agents will use git)
RUN git config --system init.defaultBranch main \
    && git config --system user.email "agent@sandbox.local" \
    && git config --system user.name "Sandbox Agent"

# Ensure pip/npm global installs work for the sandbox user
ENV PATH="/home/sandbox/.local/bin:${PATH}"
ENV HOME="/home/sandbox"

# Switch to sandbox user (K8s RunAsUser will also enforce UID 1000)
USER sandbox

# Keep the container alive so the API server can exec commands into it
CMD ["sleep", "infinity"]
