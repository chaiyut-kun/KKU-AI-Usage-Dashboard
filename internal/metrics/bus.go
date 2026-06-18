package metrics

import (
	"context"
	"log"

	"ai-usage-dashboard/internal/model"
	"ai-usage-dashboard/internal/storage"
)

const bufSize = 256

// Bus is a non-blocking event pipeline from the proxy to storage.
// The proxy publishes events; a background goroutine drains them to SQLite.
type Bus struct {
	ch chan model.Event
}

// NewBus creates a Bus with a buffered channel.
func NewBus() *Bus {
	return &Bus{ch: make(chan model.Event, bufSize)}
}

// Publish sends an event to the bus.
// If the buffer is full, the event is silently dropped to avoid blocking the request.
func (b *Bus) Publish(e model.Event) {
	select {
	case b.ch <- e:
	default:
		log.Println("metrics: channel full, dropping event")
	}
}

// Run drains events to storage until ctx is cancelled, then flushes any remaining events.
// Call this in a dedicated goroutine: go bus.Run(ctx, db).
func (b *Bus) Run(ctx context.Context, db *storage.DB) {
	for {
		select {
		case e := <-b.ch:
			if err := db.InsertEvent(e); err != nil {
				log.Printf("metrics: insert error: %v", err)
			}
		case <-ctx.Done():
			// Flush remaining events before exiting
			for {
				select {
				case e := <-b.ch:
					if err := db.InsertEvent(e); err != nil {
						log.Printf("metrics: flush error: %v", err)
					}
				default:
					return
				}
			}
		}
	}
}
