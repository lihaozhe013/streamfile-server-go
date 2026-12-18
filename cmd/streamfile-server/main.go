package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/lihaozhe013/streamfile-server-go/internal/config"
	"github.com/lihaozhe013/streamfile-server-go/internal/httpapi"
	"github.com/lihaozhe013/streamfile-server-go/internal/logging"
	"github.com/lihaozhe013/streamfile-server-go/internal/startup"
	"github.com/lihaozhe013/streamfile-server-go/internal/webui"
)

func main() {
	entryDir := "."
	if executable, err := os.Executable(); err == nil {
		entryDir = filepath.Dir(executable)
	}
	runtime, err := config.LoadRuntimeConfig(config.LoadOptions{
		PublicSource: &config.PublicSourceEnvironment{
			EntryDir: entryDir,
			Embedded: webui.HasEmbeddedShell(),
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	runtime.Assets = webui.EmbeddedAssets()
	if err := config.EnsureRuntimeDirectories(runtime); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	address := net.JoinHostPort(runtime.Server.Host, strconv.Itoa(runtime.Server.Port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	server := &http.Server{
		Handler:  httpapi.New(runtime),
		ErrorLog: log.New(os.Stderr, "", 0),
	}

	logHost := runtime.Server.Host
	if logHost == "0.0.0.0" {
		logHost = config.GetLocalIP()
	}
	logging.AppendDebugLog(
		runtime.Paths.DataRoot,
		fmt.Sprintf("[backend_server] Server started: http://%s:%d", logHost, runtime.Server.Port),
	)
	displayHost := runtime.Server.Host
	if displayHost == "0.0.0.0" || displayHost == "::" || displayHost == "" {
		displayHost = config.GetLocalIP()
		if displayHost == "0.0.0.0" || displayHost == "::" {
			displayHost = "127.0.0.1"
		}
	}
	startup.Print(os.Stdout, startup.Summary{
		Port:     runtime.Server.Port,
		LocalURL: "http://" + net.JoinHostPort(displayHost, strconv.Itoa(runtime.Server.Port)),
	})

	serveResult := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveResult <- err
	}()

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	select {
	case err := <-serveResult:
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case received := <-signals:
		signalName := "SIGTERM"
		if received == syscall.SIGINT {
			signalName = "SIGINT"
		}
		logging.AppendDebugLog(
			runtime.Paths.DataRoot,
			fmt.Sprintf("[backend_server] Received %s, shutting down", signalName),
		)
		if err := server.Shutdown(context.Background()); err != nil {
			logging.AppendDebugLog(
				runtime.Paths.DataRoot,
				fmt.Sprintf("[backend_server] Shutdown failed: %v", err),
			)
			os.Exit(1)
		}
	}
}
