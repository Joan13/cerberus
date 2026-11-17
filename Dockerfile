# ==============================================================================
# Stage 1: Build Stage (Node.js Alpine)
# ==============================================================================
FROM node:22-alpine AS builder

WORKDIR /app

# Copy root UI workspace manifests for optimal layer caching
COPY ui/package*.json ./ui/
COPY ui/packages/core/package*.json ./ui/packages/core/
COPY ui/apps/standalone/package*.json ./ui/apps/standalone/

# Install workspace dependencies
WORKDIR /app/ui
RUN npm ci

# Copy full UI codebase
COPY ui /app/ui

# Build core library and standalone shell production bundles
RUN npm run build

# ==============================================================================
# Stage 2: Production Stage (Nginx Alpine)
# ==============================================================================
FROM nginx:alpine AS runner

# Remove default nginx static assets
RUN rm -rf /usr/share/nginx/html/*

# Copy custom SPA Nginx configuration
COPY nginx.conf /etc/nginx/conf.d/default.conf

# Copy compiled standalone static distribution artifacts from builder stage
COPY --from=builder /app/ui/apps/standalone/dist /usr/share/nginx/html

# Expose HTTP port 80
EXPOSE 80

# Health check to ensure Nginx is actively responding
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:80/ || exit 1

# Launch Nginx in foreground
CMD ["nginx", "-g", "daemon off;"]
