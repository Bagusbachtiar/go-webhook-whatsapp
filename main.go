package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"whatsapp-gateway/gateway"

	"github.com/joho/godotenv"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// 1. Load the local .env configuration file
	err := godotenv.Load()
	// if env file not found then return error with the message 
	if err != nil {
		log.Println("Warning: No .env file found, reading from system env vars")
	}

	// 2. Fetch the connection string safely
	dbConnectionString := os.Getenv("DATABASE_URL")
	//if string inside env is "" means empty then return error with the message
	if dbConnectionString == "" {
		log.Fatalf("DATABASE_URL is missing from environment variables")
	}

	// 3. Initialize Connection with the Neon DB 
	dbPool, err := pgxpool.New(context.Background(), dbConnectionString)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer dbPool.Close()

	// 4. Verify cloud database connection is alive
	if err := dbPool.Ping(context.Background()); err != nil {
		log.Fatalf("Database ping failed: %v", err)
	}
	log.Println("Successfully connected to the Neon Serverless Postgres Pool!")

	// 5. payload is to Setup internal queue channel 
	//payload is internal waiting line or quueu for incoming WA Webhook.
	//chan is shorthand for channel, which is a Go concurrency primitive that allows goroutines to communicate with each other.
	payloadQueue := make(chan gateway.WhatsAppPayload, 1000)

	// 6. Start 10 database queue workers
	log.Println("Starting cloud database worker pool...")
	//asked go routines to add 10 workers to the queue, each worker will be assigned a unique ID from 1 to 10 and will listen for incoming payloads on the payloadQueue channel. Each worker will process messages concurrently, allowing for efficient handling of multiple incoming WhatsApp messages.
	for i := 1; i <= 10; i++ {
		// tells go routines to assing worker the job, like add a worker until it hits 10 worker and starting que and DB connection
		go gateway.StartWorker(i, payloadQueue, dbPool)
	}

	// 7. Initialize HTTP Handler for incoming webhooks and requests
	// verify incoming HTTP webhooks from Meta and drop them into payloadQueue
	appHandler := gateway.NewHandler(payloadQueue)
	server := &http.Server{
		Addr:    ":8080",
		Handler: appHandler,
	}

	// 1. Run ListenAndServe inside a background goroutine so main() doesn't freeze here
	go func() {
		log.Println("Gateway API running on port :8080")
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("HTTP server failed: %v", err)
		}
	}()
	
	// 2. Create a channel to listen for OS stop signals (Ctrl+C or Docker/cloud container stop)
	// Graceful Shutdown Sequence
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down gateway gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	close(payloadQueue)
	log.Println("Gateway stopped cleanly.")
}
