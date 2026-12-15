// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package command

import (
	"context"
	"time"

	"github.com/bborbe/cqrs/base"
	"github.com/bborbe/cqrs/cdb"
	"github.com/bborbe/errors"
	libkafka "github.com/bborbe/kafka"
	libkv "github.com/bborbe/kv"
	"github.com/bborbe/log"
	"github.com/bborbe/run"

	"github.com/bborbe/k8s-apply/pkg/apply"
)

// NewCommandConsumer consumes apply commands from the branch-scoped request
// topic using Kafka's committed consumer-group offsets and publishes one result
// per command.
func NewCommandConsumer(
	saramaClientProvider libkafka.SaramaClientProvider,
	syncProducer libkafka.SyncProducer,
	db libkv.DB,
	stage apply.Stage,
	prefix base.TopicPrefix,
	repoDir string,
	applier apply.Applier,
	logSamplerFactory log.SamplerFactory,
) run.Func {
	return func(ctx context.Context) error {
		saramaClient, err := saramaClientProvider.Client(ctx)
		if err != nil {
			return errors.Wrap(ctx, err, "get sarama client failed")
		}
		return cdb.RunCommandConsumerTxWithOffsetManager(
			saramaClientProvider,
			syncProducer,
			db,
			apply.SchemaID,
			libkafka.BatchSize(1),
			prefix,
			false,
			5*time.Minute,
			run.NewTrigger(),
			cdb.CommandObjectExecutorTxs{
				NewCommandObjectExecutorApply(
					stage,
					apply.NewComponentResolver(repoDir),
					applier,
					logSamplerFactory,
				),
			},
			newCommandConsumerOffsetManager(saramaClient, stage),
			libkafka.WithAutoResetOffsetOutOfRange(true),
		)(ctx)
	}
}

// CommandConsumerGroup returns the Kafka consumer group for the stage.
func CommandConsumerGroup(stage apply.Stage) libkafka.Group {
	return libkafka.Group("k8s-apply-" + string(stage))
}

// newCommandConsumerOffsetManager returns the Kafka-backed offset manager for
// the stage: the initial offset is the oldest retained offset (a pre-restart
// unprocessed request is still consumed) and the fallback is the newest.
func newCommandConsumerOffsetManager(
	saramaClient libkafka.SaramaClient,
	stage apply.Stage,
) libkafka.OffsetManager {
	return libkafka.NewSaramaOffsetManager(
		saramaClient,
		CommandConsumerGroup(stage),
		libkafka.OffsetOldest,
		libkafka.OffsetNewest,
	)
}
