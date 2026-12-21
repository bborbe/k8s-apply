// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package apply_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/bborbe/k8s-apply/pkg/apply"
)

var _ = Describe("DeploymentClient", func() {
	var (
		ctx       context.Context
		clientset *fake.Clientset
		client    apply.DeploymentClient
	)

	newDeployment := func(namespace, image string, generation int64) *appsv1.Deployment {
		return &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "karma",
				Namespace:  namespace,
				Generation: generation,
			},
			Spec: appsv1.DeploymentSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{Name: "karma", Image: image},
						},
					},
				},
			},
			Status: appsv1.DeploymentStatus{
				ObservedGeneration: generation,
				Replicas:           1,
				UpdatedReplicas:    1,
				AvailableReplicas:  1,
			},
		}
	}

	BeforeEach(func() {
		ctx = context.Background()
		clientset = fake.NewSimpleClientset(
			newDeployment("monitoring", "registry/karma:monitoring", 2),
			newDeployment("default-ns", "registry/karma:default", 7),
		)
		client = apply.NewDeploymentClient(clientset)
	})

	It("reads the images of the named namespace and leaves the decoy untouched", func() {
		images, err := client.Images(ctx, "monitoring", "karma")

		Expect(err).NotTo(HaveOccurred())
		Expect(images).To(Equal(apply.ContainerImages{"karma": "registry/karma:monitoring"}))
	})

	It("reads the status of the named namespace and leaves the decoy untouched", func() {
		status, err := client.Status(ctx, "monitoring", "karma")

		Expect(err).NotTo(HaveOccurred())
		Expect(status.Generation).To(Equal(int64(2)))
		Expect(status.ObservedGeneration).To(Equal(int64(2)))
	})

	It("patches the images of the named namespace and leaves the decoy untouched", func() {
		Expect(
			client.SetImages(
				ctx,
				"monitoring",
				"karma",
				apply.ContainerImages{"karma": "registry/karma:rolled-back"},
			),
		).To(Succeed())

		monitoring, err := clientset.AppsV1().
			Deployments("monitoring").
			Get(ctx, "karma", metav1.GetOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(monitoring.Spec.Template.Spec.Containers[0].Image).
			To(Equal("registry/karma:rolled-back"))

		decoy, err := clientset.AppsV1().
			Deployments("default-ns").
			Get(ctx, "karma", metav1.GetOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(decoy.Spec.Template.Spec.Containers[0].Image).
			To(Equal("registry/karma:default"))
	})

	It("returns nil images when the Deployment does not exist", func() {
		images, err := client.Images(ctx, "monitoring", "missing")

		Expect(err).NotTo(HaveOccurred())
		Expect(images).To(BeNil())
	})
})
