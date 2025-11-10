# Docker Build and Push Process

This document describes the process for building and pushing the dq-sip Docker image to Google Artifact Registry.

## Prerequisites

1. **Docker** must be installed and running
2. **Google Cloud SDK (gcloud)** must be installed

## Version Management

To build and push a new version, replace `1.0.0` with your desired version number in all commands below.

**Example:** To build version `1.0.1`, replace:
- `dq-sip:1.0.0` → `dq-sip:1.0.1`
- `dq-sip:latest` → `dq-sip:latest` (always keep this as `latest`)

## Build Process

The Docker image is built using a multi-stage build process:
1. **Builder stage**: Compiles the Go binary with CGO enabled (required for Opus codec)
2. **Final stage**: Uses the base image and copies the compiled binary

### Base Image

The final stage uses the base image:
```
us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0
```

## Staging

### Authentication

```bash
gcloud auth configure-docker us-west1-docker.pkg.dev
```

### Registry Information

- **Registry URL**: `us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging`
- **Image Name**: `dq-sip`
- **Version Tag**: `1.0.0`
- **Latest Tag**: `latest`

### Build and Push

**Single Command:**
```bash
docker build --platform linux/amd64 -t us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0 -f build/sip/Dockerfile . && \
docker tag us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0 us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:latest && \
docker push us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0 && \
docker push us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:latest
```

**Step by Step:**
1. **Build:**
   ```bash
   docker build --platform linux/amd64 -t us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0 -f build/sip/Dockerfile .
   ```

2. **Tag as latest:**
   ```bash
   docker tag us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0 us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:latest
   ```

3. **Push both:**
   ```bash
   docker push us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:1.0.0
   docker push us-west1-docker.pkg.dev/dev-env-dataqueue/voice-hub-staging/dq-sip:latest
   ```

## Production

### Authentication

```bash
gcloud auth configure-docker us-east1-docker.pkg.dev
```

### Registry Information

- **Registry URL**: `us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard`
- **Image Name**: `dq-sip`
- **Version Tag**: `1.0.0`
- **Latest Tag**: `latest`

### Build and Push

**Single Command:**
```bash
docker build --platform linux/amd64 -t us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0 -f build/sip/Dockerfile . && \
docker tag us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0 us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:latest && \
docker push us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0 && \
docker push us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:latest
```

**Step by Step:**
1. **Build:**
   ```bash
   docker build --platform linux/amd64 -t us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0 -f build/sip/Dockerfile .
   ```

2. **Tag as latest:**
   ```bash
   docker tag us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0 us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:latest
   ```

3. **Push both:**
   ```bash
   docker push us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0
   docker push us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:latest
   ```

## Image Details

- **Platform**: linux/amd64
- **Base Image**: `us-east1-docker.pkg.dev/voicehub-437817/voice-hub-dashboard/dq-sip:1.0.0`
- **Working Directory**: `/sip`
- **Entrypoint**: `livekit-sip --config=/sip/config.yaml`

## Troubleshooting

**Authentication errors?**
```bash
gcloud auth login
gcloud auth configure-docker us-west1-docker.pkg.dev  # For staging
gcloud auth configure-docker us-east1-docker.pkg.dev  # For production
```

**Build fails?**
- Check Docker is running: `docker ps`
- Verify network access to pull base image
- Ensure all files are in the build context

## Alternative: Using Mage

If you have `mage` installed and configured in your PATH, you can use:

```bash
mage BuildDockerLinux
```

However, this will tag the image as `latest` only. For versioned builds, use the direct Docker commands above.

