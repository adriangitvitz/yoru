package stdlib

import (
	"io"
	"os"

	"github.com/adriangitvitz/yoru/interpreter"
)

// InstallAll registers all stdlib effect providers on the interpreter.
// logWriter is where Log output goes (os.Stderr in production, a buffer in tests).
func InstallAll(interp *interpreter.Interpreter, logWriter io.Writer) {
	// JSONProvider carries the interpreter handle so JSON.decode(json, "T")
	// can validate against user-declared object types.
	interp.InstallProvider(&JSONProvider{Interp: interp})
	interp.InstallProvider(&CryptoProvider{})
	interp.InstallProvider(&TimeProvider{})
	interp.InstallProvider(NewLogProvider(logWriter, LogInfo))
	// DBProvider carries the interpreter handle so DB.transaction(fn(tx) => ...)
	// can invoke user-defined Yoru closures inside the transaction.
	// Driver selection: DB_URL env var (sqlite://path, sqlite://:memory:);
	// unset falls back to the in-memory test driver.
	interp.InstallProvider(NewDBProvider(newDBDriverFromEnv()).WithInterp(interp))
	interp.InstallProvider(NewHTTPProvider())
	interp.InstallProvider(NewSubprocessProvider())
	// Cred (AGENT-SUBSTRATE §4.2): Google first. Resolver derived from
	// GOOGLE_APPLICATION_CREDENTIALS (ADC authorized_user) or the GCE
	// metadata server. Always installed: on hosts with no credential
	// source every call fails TYPED (cred_resolver_failed /
	// cred_resolver_unconfigured), never silently — mirrors the loud-
	// failure policy of DB_URL.
	interp.InstallProvider(NewCredProvider(GoogleCredResolverFromEnv()))
	interp.InstallProvider((&FSProvider{}).WithInterp(interp))
	interp.InstallProvider(&PathProvider{})
	interp.InstallProvider(&FuzzyProvider{})
	interp.InstallProvider(&DiffProvider{})
	interp.InstallProvider(&CheckpointProvider{})
	interp.InstallProvider(NewMetricProvider())

	// Redis is opt-in: only install if REDIS_URL is set. Avoids opening a
	// pointless connection for every Yoru program that does not use it.
	if redisURL := os.Getenv("REDIS_URL"); redisURL != "" {
		if rp := NewRedisProvider(redisURL); rp != nil {
			interp.InstallProvider(rp)
		}
	}

	// RabbitMQ is opt-in. Standard URL: amqp://user:pass@host:5672/vhost.
	// Connection is dialed lazily on first use.
	if rabbitURL := os.Getenv("RABBITMQ_URL"); rabbitURL != "" {
		interp.InstallProvider(NewRabbitProvider(rabbitURL))
	}

	// SQS is opt-in: install when AWS_REGION is set. The SDK reads
	// credentials from the usual chain (env, shared file, IAM role).
	// For local emulators (ElasticMQ, LocalStack) also set SQS_ENDPOINT_URL.
	if os.Getenv("AWS_REGION") != "" {
		if sp := NewSQSProvider(); sp != nil {
			interp.InstallProvider(sp)
		}
	}

	// Kafka is opt-in. KAFKA_BROKERS is comma-separated host:port list.
	// Pure Go client, no cgo or librdkafka required.
	if brokers := os.Getenv("KAFKA_BROKERS"); brokers != "" {
		interp.InstallProvider(NewKafkaProvider(brokers))
	}
}
