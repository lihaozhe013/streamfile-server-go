FROM alpine:3
WORKDIR /app
COPY dist/bin/streamfile-server-*-linux-x64 /app/server
RUN chmod +x /app/server
ENV HOME=/app/data
EXPOSE 3000
CMD ["/app/server"]
