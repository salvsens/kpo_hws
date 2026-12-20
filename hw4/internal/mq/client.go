package mq

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	defaultConnectTimeout = 5 * time.Second
	defaultAckWait        = 30 * time.Second
	defaultFetchBatch     = 16
	defaultFetchMaxWait   = 500 * time.Millisecond
	defaultRetryDelay     = 200 * time.Millisecond
)

// ErrInvalidConfig indicates an incomplete stream or consumer configuration.
var ErrInvalidConfig = errors.New("invalid mq configuration")

// StreamConfig defines a JetStream stream and its subjects.
type StreamConfig struct {
	Name     string
	Subjects []string
}

// Validate checks that cfg has a stream name and at least one subject.
func (cfg StreamConfig) Validate() error {
	if cfg.Name == "" || len(cfg.Subjects) == 0 || slices.Contains(cfg.Subjects, "") {
		return ErrInvalidConfig
	}

	return nil
}

// ConsumerConfig defines a durable pull consumer with explicit acknowledgment.
type ConsumerConfig struct {
	Stream        string
	Durable       string
	FilterSubject string
	AckWait       time.Duration
	FetchBatch    int
	FetchMaxWait  time.Duration
}

// Validate checks that cfg has required stream, durable name, and subject.
func (cfg ConsumerConfig) Validate() error {
	if cfg.Stream == "" || cfg.Durable == "" || cfg.FilterSubject == "" {
		return ErrInvalidConfig
	}

	return nil
}

// MessageHandler processes a single broker message payload.
type MessageHandler func(ctx context.Context, msgID string, payload []byte) error

// Delivery abstracts a JetStream message for explicit Ack and Nak handling.
type Delivery interface {
	Data() []byte
	Headers() nats.Header
	Ack() error
	Nak() error
}

// Client manages a NATS connection and its JetStream context.
type Client struct {
	conn *nats.Conn
	js   jetstream.JetStream
}

// Connect opens a NATS connection with automatic reconnect and creates a JetStream handle.
func Connect(url string) (*Client, error) {
	conn, err := nats.Connect(
		url,
		nats.Timeout(defaultConnectTimeout),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(defaultRetryDelay),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to NATS %s: %w", url, err)
	}

	js, err := jetstream.New(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("create JetStream context: %w", err)
	}

	return &Client{
		conn: conn,
		js:   js,
	}, nil
}

// Close closes the underlying NATS connection.
func (c *Client) Close() {
	if c == nil || c.conn == nil {
		return
	}

	c.conn.Close()
}

// EnsureStream creates or updates a file-backed JetStream stream idempotently.
func (c *Client) EnsureStream(ctx context.Context, cfg StreamConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}

	_, err := c.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      cfg.Name,
		Subjects:  cfg.Subjects,
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
	})
	if err != nil {
		return fmt.Errorf("ensure stream %s: %w", cfg.Name, err)
	}

	return nil
}

// Publish sends payload to subject with msgID for JetStream deduplication and waits for broker ack.
func (c *Client) Publish(ctx context.Context, subject string, msgID string, payload []byte) error {
	var opts []jetstream.PublishOpt
	if msgID != "" {
		opts = append(opts, jetstream.WithMsgID(msgID))
	}

	if _, err := c.js.Publish(ctx, subject, payload, opts...); err != nil {
		return fmt.Errorf("publish to %s: %w", subject, err)
	}

	return nil
}

// Consume creates a durable explicit-ack consumer and processes messages until ctx is canceled.
func (c *Client) Consume(ctx context.Context, cfg ConsumerConfig, handler MessageHandler) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if handler == nil {
		return ErrInvalidConfig
	}

	ackWait := cmp.Or(cfg.AckWait, defaultAckWait)
	batchSize := cmp.Or(cfg.FetchBatch, defaultFetchBatch)
	maxWait := cmp.Or(cfg.FetchMaxWait, defaultFetchMaxWait)

	consumer, err := c.js.CreateOrUpdateConsumer(ctx, cfg.Stream, jetstream.ConsumerConfig{
		Durable:       cfg.Durable,
		FilterSubject: cfg.FilterSubject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       ackWait,
		DeliverPolicy: jetstream.DeliverAllPolicy,
	})
	if err != nil {
		return fmt.Errorf("ensure consumer %s/%s: %w", cfg.Stream, cfg.Durable, err)
	}

	for ctx.Err() == nil {
		consumeBatch(ctx, consumer, cfg, batchSize, maxWait, handler)
	}

	return nil
}

func consumeBatch(
	ctx context.Context,
	consumer jetstream.Consumer,
	cfg ConsumerConfig,
	batchSize int,
	maxWait time.Duration,
	handler MessageHandler,
) {
	batch, err := consumer.Fetch(batchSize, jetstream.FetchMaxWait(maxWait))
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("fetch JetStream batch", "stream", cfg.Stream, "durable", cfg.Durable, "error", err)
			sleepContext(ctx, defaultRetryDelay)
		}
		return
	}

	for msg := range batch.Messages() {
		if err := ProcessDelivery(ctx, msg, handler); err != nil {
			slog.Error("process JetStream message", "stream", cfg.Stream, "durable", cfg.Durable, "error", err)
		}
	}

	if err := batch.Error(); err != nil && !errors.Is(err, nats.ErrTimeout) && ctx.Err() == nil {
		slog.Warn("iterate JetStream batch", "stream", cfg.Stream, "durable", cfg.Durable, "error", err)
	}
}

// ProcessDelivery runs handler on msg and sends Ack on success or Nak on failure.
func ProcessDelivery(ctx context.Context, msg Delivery, handler MessageHandler) error {
	var msgID string
	if hdr := msg.Headers(); hdr != nil {
		msgID = hdr.Get(nats.MsgIdHdr)
	}

	if err := handler(ctx, msgID, msg.Data()); err != nil {
		if nakErr := msg.Nak(); nakErr != nil {
			return errors.Join(err, fmt.Errorf("nak message: %w", nakErr))
		}
		return err
	}

	if err := msg.Ack(); err != nil {
		return fmt.Errorf("ack message: %w", err)
	}

	return nil
}

func sleepContext(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
