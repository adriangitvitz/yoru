package stdlib

import (
	"context"
	"fmt"
	"os"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// SQSProvider implements the SQS effect namespace using the AWS SDK v2.
//
// The provider is configured at install time from environment:
//   - AWS_REGION (required by the SDK; commonly "us-east-1")
//   - AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY (read by the default chain)
//   - SQS_ENDPOINT_URL (optional, points at ElasticMQ / LocalStack /
//     other emulators for local development)
//
// Method shape mirrors the Rabbit provider so the Yoru-side patterns are
// interchangeable: send_message, receive_message (returns Delivery with
// body + ack_id), delete_message (the SQS "ack"), queue_size, ping.
//
// Failures come back as Result.Err{kind: "sqs_failed" | "sqs_bad_args"}.
type SQSProvider struct {
	Client   *sqs.Client
	WaitTime int32 // long-poll seconds for receive_message (0..20)
	// receipts maps the opaque ack_id we return to Yoru back to the
	// (queue_url, receipt_handle) pair we need to delete the message.
	// Keeping receipt handles out of the Yoru-visible value avoids
	// leaking the raw AWS handle string to user code.
	receipts  map[string]sqsReceipt
	nextAckID int
}

type sqsReceipt struct {
	QueueURL      string
	ReceiptHandle string
}

// NewSQSProvider builds a provider using the default AWS config chain.
// If SQS_ENDPOINT_URL is set, the SQS client is pointed there instead of
// the real AWS endpoint — required for ElasticMQ, LocalStack, etc.
// Returns nil if config loading fails (missing credentials, bad region).
func NewSQSProvider() *SQSProvider {
	cfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		return nil
	}

	var client *sqs.Client
	if endpoint := os.Getenv("SQS_ENDPOINT_URL"); endpoint != "" {
		client = sqs.NewFromConfig(cfg, func(o *sqs.Options) {
			o.BaseEndpoint = aws.String(endpoint)
		})
	} else {
		client = sqs.NewFromConfig(cfg)
	}

	return &SQSProvider{
		Client:   client,
		WaitTime: 5, // long-poll 5s by default; SQS max is 20s
		receipts: make(map[string]sqsReceipt),
	}
}

func (p *SQSProvider) EffectName() string { return "SQS" }

func (p *SQSProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		// send_message(queue_url, body) -> "ok"
		"send_message": &interpreter.BuiltinVal{Name: "SQS.send_message", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			queueURL, body, err := twoStrings("SQS.send_message", args)
			if err != nil {
				return sqsErr("sqs_bad_args", err.Error()), nil
			}
			_, err = p.Client.SendMessage(context.Background(), &sqs.SendMessageInput{
				QueueUrl:    aws.String(queueURL),
				MessageBody: aws.String(body),
			})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			return &interpreter.StringVal{V: "ok"}, nil
		}},

		// receive_message(queue_url) -> Delivery { body, ack_id }
		//
		// Long-polls up to WaitTime seconds. Returns an empty Delivery
		// (body="", ack_id="") when the queue is empty / poll times out.
		// SQS visibility timeout defaults to 30s, so an un-deleted message
		// becomes visible again automatically — that is the at-least-once
		// redelivery story.
		"receive_message": &interpreter.BuiltinVal{Name: "SQS.receive_message", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return sqsErr("sqs_bad_args", "SQS.receive_message(queue_url) takes 1 argument"), nil
			}
			queueURL, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return sqsErr("sqs_bad_args", "queue_url must be a String"), nil
			}
			out, err := p.Client.ReceiveMessage(context.Background(), &sqs.ReceiveMessageInput{
				QueueUrl:            aws.String(queueURL.V),
				MaxNumberOfMessages: 1,
				WaitTimeSeconds:     p.WaitTime,
			})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			if len(out.Messages) == 0 {
				return emptyDelivery(), nil
			}
			m := out.Messages[0]
			ackID := p.storeReceipt(queueURL.V, aws.ToString(m.ReceiptHandle))
			return &interpreter.ObjectVal{
				TypeName: "Delivery",
				Fields: map[string]interpreter.Value{
					"body":   &interpreter.StringVal{V: aws.ToString(m.Body)},
					"ack_id": &interpreter.StringVal{V: ackID},
				},
			}, nil
		}},

		// delete_message(ack_id) -> "ok"
		//
		// "Ack" in SQS terms — removes the message from the queue so it
		// will not be redelivered after the visibility timeout. Mirrors
		// Rabbit.ack from the RabbitMQ provider.
		"delete_message": &interpreter.BuiltinVal{Name: "SQS.delete_message", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return sqsErr("sqs_bad_args", "SQS.delete_message(ack_id) takes 1 argument"), nil
			}
			ackID, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return sqsErr("sqs_bad_args", "ack_id must be a String"), nil
			}
			if ackID.V == "" {
				return sqsErr("sqs_bad_args", "delete_message called with empty ack_id"), nil
			}
			r, exists := p.receipts[ackID.V]
			if !exists {
				return sqsErr("sqs_failed", "unknown ack_id: "+ackID.V), nil
			}
			delete(p.receipts, ackID.V)
			_, err := p.Client.DeleteMessage(context.Background(), &sqs.DeleteMessageInput{
				QueueUrl:      aws.String(r.QueueURL),
				ReceiptHandle: aws.String(r.ReceiptHandle),
			})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			return &interpreter.StringVal{V: "ok"}, nil
		}},

		// queue_size(queue_url) -> Int
		//
		// Returns ApproximateNumberOfMessages. SQS only exposes approximate
		// counts; do not rely on this for exact synchronization.
		"queue_size": &interpreter.BuiltinVal{Name: "SQS.queue_size", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return sqsErr("sqs_bad_args", "SQS.queue_size(queue_url) takes 1 argument"), nil
			}
			queueURL, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return sqsErr("sqs_bad_args", "queue_url must be a String"), nil
			}
			out, err := p.Client.GetQueueAttributes(context.Background(), &sqs.GetQueueAttributesInput{
				QueueUrl:       aws.String(queueURL.V),
				AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameApproximateNumberOfMessages},
			})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			countStr := out.Attributes[string(sqstypes.QueueAttributeNameApproximateNumberOfMessages)]
			var n int64
			_, _ = fmt.Sscanf(countStr, "%d", &n)
			return &interpreter.IntVal{V: n}, nil
		}},

		// create_queue(name) -> String  (returns the queue URL)
		//
		// Useful for tests / local emulators. In production you usually
		// create queues via IaC (Terraform, CloudFormation) and pass the
		// URL in via env, but having it available makes the demo runnable
		// without external tooling.
		"create_queue": &interpreter.BuiltinVal{Name: "SQS.create_queue", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return sqsErr("sqs_bad_args", "SQS.create_queue(name) takes 1 argument"), nil
			}
			name, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return sqsErr("sqs_bad_args", "name must be a String"), nil
			}
			out, err := p.Client.CreateQueue(context.Background(), &sqs.CreateQueueInput{
				QueueName: aws.String(name.V),
			})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			return &interpreter.StringVal{V: aws.ToString(out.QueueUrl)}, nil
		}},

		// ping() -> "ok"  (round-trips a list_queues to verify connectivity)
		"ping": &interpreter.BuiltinVal{Name: "SQS.ping", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			_, err := p.Client.ListQueues(context.Background(), &sqs.ListQueuesInput{})
			if err != nil {
				return sqsErr("sqs_failed", err.Error()), nil
			}
			return &interpreter.StringVal{V: "ok"}, nil
		}},
	}
}

// storeReceipt records the receipt handle behind an opaque ack_id and
// returns the id. The ack_id is what Yoru code sees; the handle never
// leaves the provider. Uses a monotonic counter so deleted ids are not
// reused — important for log correlation across many messages.
func (p *SQSProvider) storeReceipt(queueURL, handle string) string {
	p.nextAckID++
	id := fmt.Sprintf("sqs-%d", p.nextAckID)
	p.receipts[id] = sqsReceipt{QueueURL: queueURL, ReceiptHandle: handle}
	return id
}

// emptyDelivery is the "queue empty / poll timed out" sentinel returned by
// receive_message. Yoru code checks `body == ""` to detect this case.
func emptyDelivery() interpreter.Value {
	return &interpreter.ObjectVal{
		TypeName: "Delivery",
		Fields: map[string]interpreter.Value{
			"body":   &interpreter.StringVal{V: ""},
			"ack_id": &interpreter.StringVal{V: ""},
		},
	}
}

func sqsErr(kind, message string) interpreter.Value {
	errObj := &interpreter.ObjectVal{
		TypeName: "Error",
		Fields: map[string]interpreter.Value{
			"kind":    &interpreter.StringVal{V: kind},
			"message": &interpreter.StringVal{V: message},
		},
	}
	return &interpreter.EnumVal{
		TypeName: "Result",
		Variant:  "Err",
		Fields: map[string]interpreter.Value{
			"error": errObj,
		},
	}
}
