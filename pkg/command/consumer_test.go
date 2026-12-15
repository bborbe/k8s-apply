// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package command_test

import (
	"context"

	"github.com/bborbe/cqrs/base"
	"github.com/bborbe/errors"
	libkafka "github.com/bborbe/kafka"
	kafkamocks "github.com/bborbe/kafka/mocks"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/k8s-apply/pkg/apply"
	"github.com/bborbe/k8s-apply/pkg/command"
)

var _ = Describe("CommandConsumer", func() {
	Context("NewCommandConsumer", func() {
		It("returns an error when the sarama client cannot be created", func() {
			ctx := context.Background()
			provider := &kafkamocks.KafkaSaramaClientProvider{}
			provider.ClientReturns(nil, errors.New(ctx, "client failed"))

			err := command.NewCommandConsumer(
				provider,
				nil,
				nil,
				apply.Stage("dev"),
				base.TopicPrefix(""),
				"",
				nil,
				nil,
			)(ctx)

			Expect(err).NotTo(BeNil())
			Expect(err.Error()).To(ContainSubstring("get sarama client failed"))
		})
	})

	Context("CommandConsumerGroup", func() {
		DescribeTable("returns a valid stage-scoped group name",
			func(stage apply.Stage, expected libkafka.Group) {
				group := command.CommandConsumerGroup(stage)

				Expect(group).NotTo(BeEmpty())
				Expect(string(group)).To(MatchRegexp(`^[A-Za-z0-9._-]+$`))
				Expect(group).To(Equal(expected))
			},
			Entry("dev", apply.StageDev, libkafka.Group("k8s-apply-dev")),
			Entry("sun", apply.StageSun, libkafka.Group("k8s-apply-sun")),
			Entry("prod", apply.StageProd, libkafka.Group("k8s-apply-prod")),
			Entry("staging", apply.Stage("staging"), libkafka.Group("k8s-apply-staging")),
		)
	})
})
