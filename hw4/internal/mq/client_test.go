package mq_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"

	"github.com/salvsens/kpo_hws/hw4/internal/mq"
)

type fakeDelivery struct {
	data    []byte
	headers nats.Header
	ackErr  error
	nakErr  error
	acked   bool
	naked   bool
}

func (f *fakeDelivery) Data() []byte {
	return f.data
}

func (f *fakeDelivery) Headers() nats.Header {
	return f.headers
}

func (f *fakeDelivery) Ack() error {
	f.acked = true
	return f.ackErr
}

func (f *fakeDelivery) Nak() error {
	f.naked = true
	return f.nakErr
}

func TestStreamConfigValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		cfg     mq.StreamConfig
		wantErr error
	}{
		{
			name: "valid stream config",
			cfg: mq.StreamConfig{
				Name:     "ORDERS",
				Subjects: []string{"orders.payment.requested"},
			},
			wantErr: nil,
		},
		{
			name: "missing stream name",
			cfg: mq.StreamConfig{
				Subjects: []string{"orders.payment.requested"},
			},
			wantErr: mq.ErrInvalidConfig,
		},
		{
			name: "empty subjects",
			cfg: mq.StreamConfig{
				Name: "ORDERS",
			},
			wantErr: mq.ErrInvalidConfig,
		},
		{
			name: "blank subject entry",
			cfg: mq.StreamConfig{
				Name:     "ORDERS",
				Subjects: []string{""},
			},
			wantErr: mq.ErrInvalidConfig,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.cfg.Validate()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestConsumerConfigValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		cfg     mq.ConsumerConfig
		wantErr error
	}{
		{
			name: "valid consumer config",
			cfg: mq.ConsumerConfig{
				Stream:        "ORDERS",
				Durable:       "payments-inbox",
				FilterSubject: "orders.payment.requested",
			},
			wantErr: nil,
		},
		{
			name: "missing durable name",
			cfg: mq.ConsumerConfig{
				Stream:        "ORDERS",
				FilterSubject: "orders.payment.requested",
			},
			wantErr: mq.ErrInvalidConfig,
		},
		{
			name: "missing filter subject",
			cfg: mq.ConsumerConfig{
				Stream:  "ORDERS",
				Durable: "payments-inbox",
			},
			wantErr: mq.ErrInvalidConfig,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.cfg.Validate()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestProcessDelivery(t *testing.T) {
	t.Parallel()

	handlerErr := errors.New("database write failed")
	ackErr := errors.New("ack failed")

	cases := []struct {
		name        string
		msgID       string
		handlerErr  error
		ackErr      error
		wantAcked   bool
		wantNaked   bool
		wantErr     error
		wantPayload string
	}{
		{
			name:        "acks message on handler success",
			msgID:       "msg-1",
			handlerErr:  nil,
			wantAcked:   true,
			wantNaked:   false,
			wantErr:     nil,
			wantPayload: `{"order_id":"1"}`,
		},
		{
			name:        "naks message on handler error",
			msgID:       "msg-2",
			handlerErr:  handlerErr,
			wantAcked:   false,
			wantNaked:   true,
			wantErr:     handlerErr,
			wantPayload: `{"order_id":"2"}`,
		},
		{
			name:        "propagates ack error",
			msgID:       "msg-3",
			handlerErr:  nil,
			ackErr:      ackErr,
			wantAcked:   true,
			wantNaked:   false,
			wantErr:     ackErr,
			wantPayload: `{"order_id":"3"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			hdr := nats.Header{}
			hdr.Set(nats.MsgIdHdr, tc.msgID)
			msg := &fakeDelivery{
				data:    []byte(tc.wantPayload),
				headers: hdr,
				ackErr:  tc.ackErr,
			}

			var gotID string
			var gotPayload string
			err := mq.ProcessDelivery(t.Context(), msg, func(_ context.Context, msgID string, payload []byte) error {
				gotID = msgID
				gotPayload = string(payload)
				return tc.handlerErr
			})

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ProcessDelivery() error = %v, want %v", err, tc.wantErr)
			}
			if msg.acked != tc.wantAcked {
				t.Errorf("acked = %v, want %v", msg.acked, tc.wantAcked)
			}
			if msg.naked != tc.wantNaked {
				t.Errorf("naked = %v, want %v", msg.naked, tc.wantNaked)
			}
			if gotID != tc.msgID {
				t.Errorf("handler msgID = %q, want %q", gotID, tc.msgID)
			}
			if gotPayload != tc.wantPayload {
				t.Errorf("handler payload = %q, want %q", gotPayload, tc.wantPayload)
			}
		})
	}
}
