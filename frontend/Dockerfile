# The SSH client that runs in the browser. Build with: --build-context backend=../backend
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS ssh
WORKDIR /src
COPY --from=backend go.mod go.sum ./
RUN go mod download
COPY --from=backend internal/terminal internal/terminal
COPY --from=backend cmd/sshwasm cmd/sshwasm
RUN mkdir /out && GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o /out/ssh.wasm ./cmd/sshwasm \
  && cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /out/

FROM --platform=$BUILDPLATFORM node:26-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY . .
COPY --from=ssh /out/ src/ssh/
RUN npm run build && gzip -9 -k dist/assets/*.wasm

FROM nginx:1.30-alpine
COPY nginx/ /etc/nginx/
COPY --from=build /src/dist /usr/share/nginx/html
USER 101:101
EXPOSE 8080
ENTRYPOINT ["nginx", "-g", "daemon off;"]
HEALTHCHECK --interval=30s --start-period=10s --start-interval=1s CMD ["wget", "-q", "--spider", "http://127.0.0.1:8080/healthz"]
