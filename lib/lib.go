/*
 * Copyright 2021 InfAI (CC SES)
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *    http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package lib

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"time"

	connection_check_lib "github.com/SENERGY-Platform/connection-check-v2/lib"
	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/connectionlimit"
	"github.com/SENERGY-Platform/platform-connector-lib/connectionlog"
	"github.com/SENERGY-Platform/platform-connector-lib/correlation"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/command"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/errormessage"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/event"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/export"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/fog"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/health"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/notifications"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/process"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/response"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/metrics"
	"github.com/segmentio/kafka-go/compress"
)

// webhookDrainTimeout bounds how long a shutdown waits for webhooks in flight; it matches the server's WriteTimeout.
const webhookDrainTimeout = 10 * time.Second

// Start runs the connector until ctx is done. The returned channel closes once the webhook server has drained
// and producer, consumer and MQTT connection have been told to stop.
func Start(ctx context.Context, config configuration.Config, waitingRoom event.WaitingRoomIf) (stopped <-chan struct{}, err error) {
	// Kafka and MQTT outlive the shutdown signal until the webhook server has drained,
	// otherwise a publish the broker hands over during shutdown fails with "producer closed".
	shutdownSignal := ctx
	ctx, stopConnections := context.WithCancel(context.WithoutCancel(shutdownSignal))
	defer func() {
		if err != nil {
			stopConnections()
		}
	}()

	slog.SetDefault(config.GetLogger())
	asyncFlushFrequency, err := time.ParseDuration(config.AsyncFlushFrequency)
	if err != nil {
		return nil, err
	}

	correlationTimeout := 200 * time.Millisecond
	if timeout, err := time.ParseDuration(config.CorrelationTimeout); err != nil {
		config.GetLogger().Warn("invalid CorrelationTimeout; use default 200ms")
	} else {
		correlationTimeout = timeout
	}

	memcaacheUrls := StringToList(config.MemcachedUrl)

	correlationservice := correlation.New(int32(config.CorrelationExpiration), int(config.CorrelationMaxIdleConns), correlationTimeout, memcaacheUrls...)

	connector, err := platform_connector_lib.New(platform_connector_lib.Config{
		EventTimeProvider: func(msg platform_connector_lib.EventMsg) (platform_connector_lib.EventMsg, time.Time) {
			field := "timestamp_rfc3339nano"
			timestampStr, ok := msg[field]
			if !ok {
				return msg, time.Now()
			}
			timestampStr = strings.TrimSpace(timestampStr)
			delete(msg, field)
			if timestampStr == "" {
				return msg, time.Now()
			}
			timestamp, err := time.Parse(time.RFC3339Nano, timestampStr)
			if err != nil {
				return msg, time.Now()
			}
			return msg, timestamp
		},

		PartitionsNum:            config.KafkaPartitionNum,
		ReplicationFactor:        config.KafkaReplicationFactor,
		FatalKafkaError:          config.FatalKafkaError,
		Protocol:                 config.Protocol,
		KafkaGroupName:           config.KafkaGroupName,
		KafkaUrl:                 config.KafkaUrl,
		AuthExpirationTimeBuffer: config.AuthExpirationTimeBuffer,
		JwtExpiration:            config.JwtExpiration,
		JwtPrivateKey:            config.JwtPrivateKey,
		JwtIssuer:                config.JwtIssuer,
		AuthClientSecret:         config.AuthClientSecret,
		AuthAssertionKeys:        config.AuthAssertionKeys,
		AuthClientId:             config.AuthClientId,
		AuthEndpoint:             config.AuthEndpoint,
		DeviceRepoUrl:            config.DeviceRepoUrl,
		KafkaResponseTopic:       config.KafkaResponseTopic,

		IotCacheUrl:              StringToList(config.IotCacheUrls),
		DeviceExpiration:         int32(config.DeviceExpiration),
		DeviceTypeExpiration:     int32(config.DeviceTypeExpiration),
		CharacteristicExpiration: int32(config.CharacteristicExpiration),

		TokenCacheUrl:        StringToList(config.TokenCacheUrls),
		TokenCacheExpiration: int32(config.TokenCacheExpiration),

		Debug: config.Debug,

		Validate:                       config.Validate,
		ValidateAllowMissingField:      config.ValidateAllowMissingField,
		ValidateAllowUnknownField:      config.ValidateAllowUnknownField,
		ValidateAllowStructureWildcard: config.ValidateAllowStructureWildcard,

		PublishToPostgres: config.PublishToPostgres,
		PostgresHost:      config.PostgresHost,
		PostgresPort:      config.PostgresPort,
		PostgresUser:      config.PostgresUser,
		PostgresPw:        config.PostgresPw,
		PostgresDb:        config.PostgresDb,

		HttpCommandConsumerPort: config.HttpCommandConsumerPort,

		SyncCompression:     getKafkaCompression(config.SyncCompression),
		AsyncCompression:    getKafkaCompression(config.AsyncCompression),
		AsyncFlushFrequency: asyncFlushFrequency,
		AsyncFlushMessages:  int(config.AsyncFlushMessages),
		AsyncPgThreadMax:    int(config.AsyncPgThreadMax),

		KafkaConsumerMinBytes: int(config.KafkaConsumerMinBytes),
		KafkaConsumerMaxBytes: int(config.KafkaConsumerMaxBytes),
		KafkaConsumerMaxWait:  config.KafkaConsumerMaxWait,

		IotCacheTimeout:      config.IotCacheTimeout,
		IotCacheMaxIdleConns: int(config.IotCacheMaxIdleConns),

		DeviceTypeTopic: config.DeviceTypeTopic,

		NotificationUrl:  config.NotificationUrl,
		PermissionsV2Url: config.PermissionsV2Url,

		KafkaTopicConfigs: config.KafkaTopicConfigs,

		NotificationsIgnoreDuplicatesWithinS: config.NotificationsIgnoreDuplicatesWithinS,
		NotificationUserOverwrite:            config.NotificationUserOverwrite,
		DeveloperNotificationUrl:             config.DeveloperNotificationUrl,
		MutedUserNotificationTitles:          config.MutedUserNotificationTitles,

		InitTopics: config.InitTopics,

		LogLevel: config.LogLevel,
		Logger:   config.GetLogger(),
	})
	if err != nil {
		config.GetLogger().Error("unable to lib init", "error", err)
		return nil, err
	}

	if config.Debug {
		connector.IotCache.Debug = true
	}

	err = connector.InitProducer(ctx, []platform_connector_lib.Qos{platform_connector_lib.Async, platform_connector_lib.Sync, platform_connector_lib.SyncIdempotent})
	if err != nil {
		config.GetLogger().Error("unable to init producer", "error", err)
		return nil, err
	}

	logProducer, err := connector.GetProducer(platform_connector_lib.Qos(config.ConnectionLogQos))
	if err != nil {
		log.Println("ERROR: logger ", err)
		return nil, err
	}

	var logger connectionlog.Logger
	if config.ConnectionCheckUrl != "" {
		var httpTimeout time.Duration
		httpTimeout, err = time.ParseDuration(config.ConnectionCheckHttpTimeout)
		if err != nil && config.ConnectionCheckHttpTimeout != "" {
			config.GetLogger().Warn("invalid ConnectionCheckHttpTimeout; use default 15s")
			httpTimeout = 15 * time.Second
		}
		logger, err = connectionlog.NewWithProducerAndConnCheck(logProducer, connection_check_lib.New(&http.Client{Timeout: httpTimeout}, config.ConnectionCheckUrl), config.DeviceLogTopic, config.GatewayLogTopic)
	} else {
		logger, err = connectionlog.NewWithProducer(logProducer, config.DeviceLogTopic, config.GatewayLogTopic)
	}
	if err != nil {
		config.GetLogger().Error("unable to init connection logger", "error", err)
		return nil, err
	}

	m, err := metrics.NewMetrics()
	if err != nil {
		config.GetLogger().Error("unable to init metrics", "error", err)
		return nil, err
	}

	processHandler, err := process.NewFromConfig(config, connector)
	if err != nil {
		config.GetLogger().Error("unable to init process handler", "error", err)
		return nil, err
	}

	handlers := []handler.Handler{
		event.New(config, connector, waitingRoom),
		response.New(config, connector, correlationservice),
		command.New(config, connector, logger),
		processHandler,
		export.New(connector.Security()),
		notifications.New(connector.Security()),
		errormessage.New(config, connector, correlationservice, m),
	}
	if config.FogHandlerTopicPrefix != "" && config.FogHandlerTopicPrefix != "-" {
		fogHandler, err := fog.NewFromConfig(config, connector)
		if err != nil {
			config.GetLogger().Error("unable to init fog handler", "error", err)
			return nil, err
		}
		handlers = append(handlers, fogHandler)
	}
	if health.Enabled(config.HealthTopic) {
		healthHandler, err := health.NewFromConfig(config, connector, connector.Security(), connector.Iot())
		if err != nil {
			config.GetLogger().Error("unable to init health handler", "error", err)
			return nil, err
		}
		handlers = append(handlers, healthHandler)
	}

	var connectionLimit *connectionlimit.ConnectionLimitHandler
	if config.ConnectionLimitCount > 0 {
		connectionLimit = connectionlimit.New(config.ConnectionLimitCount, int32(config.ConnectionLimitDurationInSeconds), memcaacheUrls...)
	}

	webhookServer := InitWebhooks(config, connector, logger, handlers, connectionLimit)
	StartTokenSessionSweeper(ctx, config)

	if config.StartupDelay != 0 {
		time.Sleep(time.Duration(config.StartupDelay) * time.Second)
	}

	var mqtt Mqtt
	for i := 0; i < 10; i++ {
		mqtt, err = MqttStart(ctx, config)
		if err == nil {
			break
		}
		time.Sleep(5 * time.Second)
	}
	if err != nil {
		config.GetLogger().Error("unable to start mqtt connection", "error", err)
		return nil, err
	}

	if config.CommandWorkerCount > 1 {
		connector.SetAsyncCommandHandler(GetQueuedCommandHandler(ctx, correlationservice, mqtt, config))
	} else {
		connector.SetAsyncCommandHandler(GetCommandHandler(correlationservice, mqtt, config))
	}

	err = connector.StartConsumer(ctx)
	if err != nil {
		config.GetLogger().Error("unable to start consumer", "error", err)
		return nil, err
	}

	return drainThenStop(shutdownSignal, webhookServer, webhookDrainTimeout, stopConnections, config.GetLogger()), nil
}

// drainThenStop waits for shutdownSignal, lets the server finish its requests in flight and only then calls stop.
func drainThenStop(shutdownSignal context.Context, server *http.Server, timeout time.Duration, stop func(), logger *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-shutdownSignal.Done()
		drainCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := server.Shutdown(drainCtx); err != nil {
			logger.Error("webhook server did not drain in time", "error", err)
		}
		stop()
	}()
	return done
}

func getKafkaCompression(compression string) compress.Compression {
	switch strings.ToLower(compression) {
	case "":
		return compress.None
	case "-":
		return compress.None
	case "none":
		return compress.None
	case "gzip":
		return compress.Gzip
	case "snappy":
		return compress.Snappy
	}
	slog.Default().Warn("unknown compression --> fallback to none", "compression", compression)
	return compress.None
}
