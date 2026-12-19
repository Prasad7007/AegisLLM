package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Prasad7007/aegisllm/services/gateway/internal/auth"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/cache"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/config"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/embedclient"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/handler"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/middleware"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/proxy"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))
	slog.SetDefault(logger)

	redisClient := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		Protocol: 2,
	})
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := redisClient.Ping(ctx).Err(); err != nil {
		cancel()
		logger.Error("failed to connect to redis", "error", err)
		os.Exit(1)
	}

	pgPool, err := pgxpool.New(ctx, cfg.PostgresDSN)
	if err != nil {
		cancel()
		logger.Error("failed to create postgres pool", "error", err)
		os.Exit(1)
	}
	defer pgPool.Close()

	if err := pgPool.Ping(ctx); err != nil {
		cancel()
		logger.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}

	semanticCache := cache.NewSemanticCache(redisClient, cfg.CacheSimilarityThreshold, cfg.CacheTTLSeconds)
	if err := semanticCache.EnsureIndex(ctx); err != nil {
		cancel()
		logger.Error("failed to ensure redis vector index", "error", err)
		os.Exit(1)
	}
	cancel()

	embedder, err := embedclient.New(cfg.EmbedderGRPCAddr)
	if err != nil {
		logger.Error("failed to initialize embedder grpc client", "error", err)
		os.Exit(1)
	}
	defer embedder.Close()

	tenantRepo := auth.NewPostgresTenantRepo(pgPool)
	authenticator := auth.NewAuthenticator(
		tenantRepo,
		cfg.AuthCacheSize,
		time.Duration(cfg.AuthCacheTTLSeconds)*time.Second,
	)

	upstream := proxy.NewUpstreamClient(cfg.GroqBaseURL, cfg.GroqAPIKey)
	chatHandler := handler.NewChatHandler(embedder, semanticCache, upstream, cfg.CacheMaxTemperature, logger)

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v1 := router.Group("/v1")
	v1.Use(middleware.RequireAuth(authenticator))
	v1.POST("/chat/completions", chatHandler.HandleChatCompletions)

	srv := &http.Server{
		Addr:              ":" + cfg.GatewayPort,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("aegisllm gateway listening", "port", cfg.GatewayPort)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info("shutting down gateway", "signal", sig.String())

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
