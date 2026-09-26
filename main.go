package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed config.json
var configData []byte

type Config struct {
	Host   string `json:"host"`
	Port   int    `json:"port"`
	DBName string `json:"dbname"`
}

var (
	infoLog *log.Logger
	errLog  *log.Logger
)
var versionRe = regexp.MustCompile(`^PostgreSQL\s+18\.`)

func main() {

	infoWriters := []io.Writer{os.Stdout}
	errWriters := []io.Writer{os.Stderr}

	logFile := os.Getenv("LOG_FILE")
	if logFile != "" {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
		if err != nil {
			log.Fatalf("cannot open log file %q: %v", logFile, err)
		}
		defer f.Close()
		infoWriters = append(infoWriters, f)
		errWriters = append(errWriters, f)
	}

	infoLog = log.New(io.MultiWriter(infoWriters...), "[INFO] ", log.LstdFlags)
	errLog = log.New(io.MultiWriter(errWriters...), "[ERROR] ", log.LstdFlags)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	user := os.Getenv("PG_USER")
	password := os.Getenv("PG_PASSWORD")
	if user == "" || password == "" {
		errLog.Fatalf("PG_USER and PG_PASSWORD environment vars must be set")
	}

	interval := 5 * time.Minute
	if v := os.Getenv("PING_INTERVAL"); v != "" {
		infoLog.Printf("ping interval %s", v)
		d, err := time.ParseDuration(v)
		if err != nil {
			errLog.Fatalf("Invalid PING interval %q: %v", v, err)
		}
		if d <= 0 {
			errLog.Fatalf("ping interval must be positive")
		}
		interval = d
	}
	infoLog.Printf("stating pinger: host%s port%d db%s interval%s", cfg.Host, cfg.Port, cfg.DBName, interval)

	poolConfig, err := pgxpool.ParseConfig("")
	if err != nil {
		log.Fatalf("pase pool config: %v", err)
	}

	poolConfig.ConnConfig.Host = cfg.Host
	poolConfig.ConnConfig.Port = uint16(cfg.Port)
	poolConfig.ConnConfig.User = user
	poolConfig.ConnConfig.Password = password
	poolConfig.ConnConfig.Database = cfg.DBName
	poolConfig.ConnConfig.ConnectTimeout = 5 * time.Second
	poolConfig.MaxConns = 2
	poolConfig.MinConns = 0
	poolConfig.MaxConnIdleTime = time.Minute

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	firstCheck(poolConfig)
	for range ticker.C {
		firstCheck(poolConfig)
	}
}

func firstCheck(poolConfig *pgxpool.Config) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		errLog.Printf("create pool: %v", err)
		return
	}

	var version string
	if err := pool.QueryRow(ctx, "SELECT version();").Scan(&version); err != nil {
		errLog.Printf("query version failed: %v", err)
		return
	}

	if !versionRe.MatchString(strings.TrimSpace(version)) {
		infoLog.Printf("unexpected version response: %q", version)
		return
	}
	infoLog.Printf("OK: %s", version)
}

func loadConfig() (*Config, error) {

	var cfg Config
	if err := json.Unmarshal(configData, &cfg); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	if cfg.Port == 0 {
		cfg.Port = 5432
	}
	if cfg.Host == "" || cfg.DBName == "" {
		return nil, fmt.Errorf("host and dbname is nessesary")
	}
	return &cfg, nil
}
