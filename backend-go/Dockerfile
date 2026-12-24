FROM golang:1.23-alpine AS builder
WORKDIR /app
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o server ./cmd/server

FROM alpine:3.20
WORKDIR /app
# ffmpeg: dựng video ở mục "Tạo video". yt-dlp + ffmpeg: tải video YouTube / Facebook / Instagram cho "Tự động đăng" và nút tải video từ link (bản mới nhất mỗi lần build, vì YouTube hay đổi)
RUN apk add --no-cache ca-certificates tzdata python3 ffmpeg \
 && wget -qO /usr/local/bin/yt-dlp https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp \
 && chmod a+rx /usr/local/bin/yt-dlp
ENV TZ=Asia/Ho_Chi_Minh
COPY --from=builder /app/server .
RUN mkdir -p /app/uploads/inbox /app/uploads/auto /app/uploads/posts /app/uploads/videos
EXPOSE 8080
CMD ["./server"]