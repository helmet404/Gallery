package main

import (
	"bufio"
	"strings"

	"context"
	"errors"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"gallery/internal/ai"
	"gallery/internal/config"
	"gallery/internal/media"
	"gallery/internal/server"
	"gallery/internal/store"
	"gallery/internal/version"
	"gallery/web"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println("gallery", version.Version)
		return
	}
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("gallery: ")
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "-reset-password" {
		resetPassword(cfg, os.Args[2:])
		return
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "gallery.db"))
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	tools := media.Detect(media.Options{FFmpeg: cfg.FFmpeg, FFprobe: cfg.FFprobe, Vips: cfg.Vips, VipsHeader: cfg.VipsHeader, Exiftool: cfg.Exiftool, DcrawEmu: cfg.DcrawEmu,
		ThumbSize: cfg.ThumbSize, PreviewSize: cfg.PreviewSize, VideoCRF: cfg.VideoCRF, VideoPreset: cfg.VideoPreset, MaxWebH: cfg.MaxWebHeight})
	log.Printf("version %s", version.Version)
	log.Printf("tools: %s", tools.Summary())
	if !tools.HasFFmpeg {
		log.Printf("WARNING: ffmpeg/ffprobe not found - video support and editing are disabled")
	}
	if !tools.HasVips {
		log.Printf("WARNING: libvips not found - falling back to ffmpeg for thumbnails (no HEIC/HEIF support)")
	}
	if !tools.HasExif {
		log.Printf("WARNING: exiftool not found - EXIF dates/GPS/Live Photo pairing by content id are disabled")
	}

	aic := ai.New(cfg.AIURL, cfg.AIToken)
	if aic.Enabled() {
		log.Printf("AI service: %s", cfg.AIURL)
	} else {
		log.Printf("AI service disabled (set GALLERY_AI_URL to enable tagging/faces/OCR/semantic search)")
	}

	srv, err := server.New(cfg, st, tools, aic, web.FS())
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.Start(ctx); err != nil {
		log.Fatal(err)
	}

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No Read/WriteTimeout: uploads and video streams can legitimately take hours.
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	log.Printf("listening on http://%s  (data: %s)", cfg.Addr, cfg.DataDir)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	log.Printf("bye")
}

// resetPassword sets a new password for an existing user: gallery -reset-password USER, the new password on stdin.
// It talks to the database directly, so it works while the service is running and when nobody can sign in.
func resetPassword(cfg *config.Config, args []string) {
	if len(args) != 1 {
		log.Fatal("usage: echo 'new password' | gallery -reset-password USERNAME   (GALLERY_DATA must point at the library)")
	}
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pw := strings.TrimRight(line, "\r\n")
	if len(pw) < 8 {
		log.Fatal("the new password (first line of stdin) must be at least 8 characters")
	}
	dbPath := filepath.Join(cfg.DataDir, "gallery.db")
	if _, err := os.Stat(dbPath); err != nil {
		log.Fatalf("no library at %s (set GALLERY_DATA)", dbPath)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	u, err := st.UserByName(ctx, strings.TrimSpace(args[0]))
	if err != nil {
		log.Fatalf("no user named %q", args[0])
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), 12)
	if err != nil {
		log.Fatal(err)
	}
	if err := st.SetPassword(ctx, u.ID, string(h)); err != nil {
		log.Fatal(err)
	}
	_ = st.DeleteUserSessions(ctx, u.ID) // sign the user out everywhere
	fmt.Printf("password changed for %q; they were signed out everywhere\n", u.Username)
}
