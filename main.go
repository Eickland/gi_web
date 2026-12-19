// Команда giweb — сервер сайта отрядов Genshin Impact.
//
// Сервер ничего не считает: он отдаёт готовые HTML-страницы основного
// проекта и достраивает над ними навигацию, фильтр по персонажам и
// списки отрядов одного ДД.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"giweb/internal/web"
)

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := flag.String("addr", env("GIWEB_ADDR", ":8080"), "адрес и порт, например :8080 или 127.0.0.1:8090")
	configPath := flag.String("config", env("GIWEB_CONFIG", "content.json"), "путь к файлу конфига")
	contentRoot := flag.String("content", env("GIWEB_CONTENT", "./content"), "каталог с готовыми HTML-страницами")
	flag.Parse()

	logger := log.New(os.Stdout, "", log.LstdFlags)

	cfg, err := web.LoadConfig(*configPath)
	if err != nil {
		logger.Fatalf("не удалось загрузить конфиг: %v", err)
	}
	srv, err := web.New(cfg, *contentRoot, logger)
	if err != nil {
		logger.Fatalf("не удалось поднять сервер: %v", err)
	}
	defer srv.Close()

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		WriteTimeout:      5 * time.Minute,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Printf("слушаю %s", *addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Printf("получен %s, останавливаюсь", sig)
	case err := <-errCh:
		if err != nil {
			logger.Fatalf("сервер остановился: %v", err)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		logger.Printf("остановка: %v", err)
	}
}
