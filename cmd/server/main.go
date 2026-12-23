package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
	"github.com/rs/cors"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/sync/errgroup"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/danilov-go/gophprofile/internal/broker"
	"github.com/danilov-go/gophprofile/internal/config"
	"github.com/danilov-go/gophprofile/internal/handler"
	"github.com/danilov-go/gophprofile/internal/imaging"

	"github.com/danilov-go/gophprofile/internal/observability"
	"github.com/danilov-go/gophprofile/internal/publisher"
	"github.com/danilov-go/gophprofile/internal/repository/db"
	"github.com/danilov-go/gophprofile/internal/repository/s3"
	"github.com/danilov-go/gophprofile/internal/server"
	"github.com/danilov-go/gophprofile/internal/service"
)

var (
	buildVersion = "N/A"
	buildDate    = "N/A"
	buildCommit  = "N/A"
)

func main() {
	config.PrintBuild(os.Stdout, buildVersion, buildDate, buildCommit)
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	defer stop()
	cfg := &config.ConfigServer{}
	if err := cfg.Parse(); err != nil {
		fmt.Fprint(os.Stderr, "ошибка парсинга конфигурации сервера")
		return err
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "ошибка валидации конфигурации сервера: %v\n", err)
		return err
	}
	res, err := observability.NewResource(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ошибка инициализации observability: %v\n", err)
		return err
	}
	logger, shutdownLogger, err := observability.NewLogger(ctx, res, cfg.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ошибка инициализации логера: %v\n", err)
		return err
	}
	defer shutdownLogger()
	shutdownTracer, err := observability.NewTracer(ctx, res)
	if err != nil {
		logger.Error("ошибка инициализации трейсера", "error", err)
		return err
	}
	defer shutdownTracer()
	m, shutdownMetrics, err := observability.NewMetrics(ctx, res)
	if err != nil {
		logger.Error("ошибка инициализации метрик", "error", err)
		return err
	}
	defer shutdownMetrics()
	storageDB, err := db.InitDB(cfg.DatabaseDSN, m)
	if err != nil {
		logger.Error("ошибка инициализации базы данных", "error", err)
		return err
	}
	defer func() { _ = storageDB.Close() }()
	clientS3, err := s3.NewS3Client(ctx, cfg.S3)
	if err != nil {
		logger.Error("ошибка инициализации S3 клиента", "error", err)
		return err
	}
	producer, err := broker.NewProducer(cfg.Kafka.Brokers, cfg.Kafka.Topic)
	if err != nil {
		logger.Error("ошибка инициализации брокера", "error", err)
		return err
	}
	defer func() { _ = producer.Close() }()
	converter := imaging.NewConverter()
	srvc := service.NewService(storageDB, clientS3, producer, converter, m)
	h := handler.NewHandler(srvc, logger.With("component", "handler"), cfg.WebPath)
	g, gCtx := errgroup.WithContext(ctx)
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Handle("/metrics", promhttp.Handler())
	r.Group(func(r chi.Router) {
		r.Use(otelhttp.NewMiddleware("http-server"))
		r.Use(handler.RequestLogger(logger.With("component", "http")))
		c := cors.New(cors.Options{
			AllowedOrigins:   []string{cfg.Net},
			AllowedMethods:   []string{"GET", "POST", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Content-Type", "Authorization"},
			ExposedHeaders:   []string{"ETag"},
			AllowCredentials: false,
			MaxAge:           300,
		})
		r.Use(c.Handler)
		r.Use(middleware.ClientIPFromRemoteAddr)
		r.Use(httprate.LimitBy(100, time.Minute, func(r *http.Request) (string, error) {
			return httprate.CanonicalizeIP(middleware.GetClientIP(r.Context())), nil
		}))
		r.Get("/web/upload", h.GetForm)
		r.Get("/web/gallery/{user_id}", h.GetGallery)
		r.Get("/health", h.Health)
		r.Route("/api/v1", func(r chi.Router) {
			r.Get("/avatars/{avatar_id}", h.GetAvatar)
			r.Get("/avatars/{avatar_id}/metadata", h.GetAvatarMetadata)
			r.Get("/users/{user_id}/avatar", h.GetUserAvatar)
			r.Get("/users/{user_id}/avatars", h.GetUserAvatars)
			r.Post("/avatars", h.ValidateUserID(cfg.SecretKey, h.UploadAvatar))
			r.Delete("/avatars/{avatar_id}", h.ValidateUserID(cfg.SecretKey, h.DeleteAvatar))
			r.Delete("/users/{user_id}/avatar", h.ValidateUserID(cfg.SecretKey, h.DeleteUserAvatar))
		})
	})
	publisher := publisher.NewEventPublisher(storageDB, producer, logger.With("component", "publisher"), cfg.PollInterval, cfg.EventLimit, m)
	g.Go(func() error {
		return publisher.Run(gCtx)
	})
	serv := server.New(cfg.Net, logger.With("component", "server"), r)
	g.Go(func() error {
		logger.Info("Сервер запущен", "addr", cfg.Net)
		return serv.Run()
	})
	g.Go(func() error {
		<-gCtx.Done()
		stop()
		return serv.Stop(context.WithoutCancel(ctx))
	})
	if err := g.Wait(); err != nil {
		logger.Error("сервер аварийно завершил работу", "err", err)
		return err
	}
	return nil
}
