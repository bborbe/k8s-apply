// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package command

import (
	libkafka "github.com/bborbe/kafka"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/k8s-apply/pkg/apply"
)

var _ = Describe("newCommandConsumerOffsetManager", func() {
	It("uses the oldest offset as initial and the newest as fallback", func() {
		offsetManager := newCommandConsumerOffsetManager(nil, apply.StageDev)

		Expect(offsetManager.InitialOffset()).To(Equal(libkafka.OffsetOldest))
		Expect(offsetManager.FallbackOffset()).To(Equal(libkafka.OffsetNewest))
		Expect(CommandConsumerGroup(apply.StageDev)).To(Equal(libkafka.Group("k8s-apply-dev")))
	})
})
