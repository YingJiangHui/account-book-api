package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"account-book-api/internal/auth"
	"account-book-api/internal/config"
	"account-book-api/internal/httpapi"
	"account-book-api/internal/llm"
	"account-book-api/internal/records"
	"account-book-api/internal/store"
	"account-book-api/internal/syncer"
	"account-book-api/internal/user"
	"account-book-api/internal/voucher"
)

func main() {
	log.SetOutput(os.Stdout)
	log.Println("starting account-book-api")
	settings := config.Load()
	log.Printf("config port=%d minio=%s", settings.APIPort, settings.MinioEndpoint)
	ctx, cancelBoot := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelBoot()
	st, err := store.Connect(ctx, settings.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()
	log.Println("database connected")
	if err := st.EnsureSchema(ctx); err != nil {
		log.Fatalf("schema: %v", err)
	}
	log.Println("schema ready")
	vs, err := voucher.New(settings, st)
	if err != nil {
		log.Fatalf("minio: %v", err)
	}
	bucketCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	if err := vs.EnsureBucket(bucketCtx); err != nil {
		log.Printf("minio ensure bucket: %v", err)
	}
	cancel()

	srv := &httpapi.Server{
		Settings: settings,
		Store:    st,
		Auth:     auth.NewVerifier(settings),
		Users:    &user.Service{Store: st},
		Sync:     &syncer.Service{Store: st},
		Voucher:  vs,
		LLM:      llm.New(settings),
		Records:  &records.Service{Store: st},
	}

	addr := fmt.Sprintf("%s:%d", settings.APIHost, settings.APIPort)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("account-book-api listening on %s", addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancelShutdown()
	_ = httpServer.Shutdown(shutdownCtx)
}
