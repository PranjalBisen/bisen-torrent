package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bisen-torrent/p2p"
	"bisen-torrent/torrent"
	"bisen-torrent/tracker"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	var err error
	switch os.Args[1] {
	case "create":
		err = runCreate(os.Args[2:])
	case "tracker":
		err = runTracker(os.Args[2:])
	case "run":
		err = runNode(os.Args[2:])
	default:
		usage()
		os.Exit(1)
	}

	if err != nil {
		log.Fatal(err)
	}
}

func usage() {
	fmt.Println("Usage:")
	fmt.Println("  create  --file <in> --out <out.torrent> --tracker <url> [--piece-len 262144]")
	fmt.Println("  tracker [--addr 127.0.0.1:8080]")
	fmt.Println("  run     --torrent <file.torrent> --port <6881> --out <path> [--seed] [--delay 0ms]")
}

func runCreate(args []string) error {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	filePath := fs.String("file", "", "source file path")
	outPath := fs.String("out", "", "output .torrent path")
	trackerURL := fs.String("tracker", "http://127.0.0.1:8080/announce", "tracker announce URL")
	pieceLen := fs.Int("piece-len", 262144, "piece length in bytes")
	_ = fs.Parse(args)

	if *filePath == "" || *outPath == "" {
		return fmt.Errorf("--file and --out are required")
	}
	if err := torrent.Create(*filePath, *trackerURL, *outPath, *pieceLen); err != nil {
		return err
	}
	tf, err := torrent.Open(*outPath)
	if err != nil {
		return err
	}
	fmt.Printf("created %s (%s, %d bytes, %d pieces, info_hash=%x)\n",
		*outPath, tf.Name, tf.Length, len(tf.PieceHashes), tf.InfoHash)
	return nil
}

func runTracker(args []string) error {
	fs := flag.NewFlagSet("tracker", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	_ = fs.Parse(args)

	srv := &http.Server{
		Addr:    *addr,
		Handler: tracker.New(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("tracker listening on http://%s/announce", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func runNode(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	torrentPath := fs.String("torrent", "", ".torrent file path")
	port := fs.Int("port", 6881, "TCP listen port")
	outPath := fs.String("out", "", "input file (--seed) or output file path")
	seed := fs.Bool("seed", false, "seed an existing complete file")
	delay := fs.Duration("delay", 0, "optional upload delay per 16 KiB block")
	_ = fs.Parse(args)

	if *torrentPath == "" || *outPath == "" {
		return fmt.Errorf("--torrent and --out are required")
	}
	if *port < 1 || *port > 65535 {
		return fmt.Errorf("invalid port: %d", *port)
	}

	tf, err := torrent.Open(*torrentPath)
	if err != nil {
		return err
	}

	node, err := p2p.NewNode(tf, uint16(*port), *outPath, *seed, *delay)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return node.Run(ctx)
}
