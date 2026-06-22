package cmd

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/revanarealty/mailcatcher/internal/httpsrv"
	"github.com/revanarealty/mailcatcher/internal/smtpsrv"
	"github.com/revanarealty/mailcatcher/internal/store"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

func newServeCommand() *cobra.Command {
	var (
		smtpAddr    string
		httpAddr    string
		maxMessages int
		logLevel    string
		logPretty   bool
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the SMTP listener and the HTTP API",
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := buildLogger(logLevel, logPretty)
			st := store.New(maxMessages)

			// HTTP API (Mailpit-compatible) — wrapped in http.Server for graceful shutdown.
			httpSrv := &http.Server{
				Addr:              httpAddr,
				Handler:           (&httpsrv.Server{Store: st, Log: log}).Router(),
				ReadHeaderTimeout: 10 * time.Second,
			}

			// SMTP listener — anonymous catch-all.
			be := &smtpsrv.Backend{Store: st, Log: log}
			smtpSrv := smtp.NewServer(be)
			smtpSrv.Addr = smtpAddr
			smtpSrv.Domain = "mailcatcher.local"
			smtpSrv.ReadTimeout = 30 * time.Second
			smtpSrv.WriteTimeout = 30 * time.Second
			smtpSrv.MaxMessageBytes = 50 * 1024 * 1024
			smtpSrv.MaxRecipients = 200
			smtpSrv.AllowInsecureAuth = true

			errCh := make(chan error, 2)
			go func() {
				log.Info().Str("addr", httpAddr).Msg("HTTP API listening")
				if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- err
				}
			}()
			go func() {
				log.Info().Str("addr", smtpAddr).Int("max_messages", maxMessages).Msg("SMTP listening")
				if err := smtpSrv.ListenAndServe(); err != nil && !errors.Is(err, smtp.ErrServerClosed) {
					errCh <- err
				}
			}()

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			select {
			case err := <-errCh:
				return err
			case <-ctx.Done():
				log.Info().Msg("shutting down")
			}

			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutdownCtx)
			_ = smtpSrv.Close()
			return nil
		},
	}

	cmd.Flags().StringVar(&smtpAddr, "smtp", envOr("MC_SMTP_ADDR", ":1025"), "SMTP listen address (env MC_SMTP_ADDR)")
	cmd.Flags().StringVar(&httpAddr, "http", envOr("MC_HTTP_ADDR", ":8025"), "HTTP API listen address (env MC_HTTP_ADDR)")
	cmd.Flags().IntVar(&maxMessages, "max-messages", envIntOr("MC_MAX_MESSAGES", 5000), "Max stored messages, 0 = unbounded (env MC_MAX_MESSAGES)")
	cmd.Flags().StringVar(&logLevel, "log-level", envOr("MC_LOG_LEVEL", "info"), "Log level (env MC_LOG_LEVEL)")
	cmd.Flags().BoolVar(&logPretty, "log-pretty", envOr("MC_LOG_PRETTY", "true") != "false", "Pretty console logs (env MC_LOG_PRETTY)")
	return cmd
}

func buildLogger(level string, pretty bool) zerolog.Logger {
	zerolog.TimeFieldFormat = time.RFC3339Nano
	lvl, err := zerolog.ParseLevel(level)
	if err != nil {
		lvl = zerolog.InfoLevel
	}
	var w zerolog.LevelWriter
	if pretty {
		w = zerolog.MultiLevelWriter(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
	} else {
		w = zerolog.MultiLevelWriter(os.Stderr)
	}
	return zerolog.New(w).Level(lvl).With().Timestamp().Logger()
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envIntOr(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
