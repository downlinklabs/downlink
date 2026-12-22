package fetcher

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("EnsureSigningKey", func() {
	newNamespace := func() string {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "signing-"}}
		Expect(k8sClient.Create(suiteCtx, ns)).To(Succeed())
		return ns.Name
	}

	It("creates a Secret with a random key the first time and reuses it afterwards", func() {
		ns := newNamespace()

		first, err := EnsureSigningKey(suiteCtx, k8sClient, ns, signingSecretName)
		Expect(err).NotTo(HaveOccurred())
		Expect(len(first)).To(BeNumerically(">=", minSigningKeyBytes))

		secret := &corev1.Secret{}
		Expect(k8sClient.Get(suiteCtx, client.ObjectKey{Namespace: ns, Name: signingSecretName}, secret)).To(Succeed())
		Expect(secret.Data[signingKeyDataKey]).To(Equal(first))

		second, err := EnsureSigningKey(suiteCtx, k8sClient, ns, signingSecretName)
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(Equal(first))
	})

	It("generates different keys in different namespaces", func() {
		a, err := EnsureSigningKey(suiteCtx, k8sClient, newNamespace(), signingSecretName)
		Expect(err).NotTo(HaveOccurred())
		b, err := EnsureSigningKey(suiteCtx, k8sClient, newNamespace(), signingSecretName)
		Expect(err).NotTo(HaveOccurred())
		Expect(a).NotTo(Equal(b))
	})

	It("uses an existing key", func() {
		ns := newNamespace()
		key := []byte("0123456789abcdef0123456789abcdef-existing")
		Expect(k8sClient.Create(suiteCtx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: signingSecretName},
			Data:       map[string][]byte{signingKeyDataKey: key},
		})).To(Succeed())

		got, err := EnsureSigningKey(suiteCtx, k8sClient, ns, signingSecretName)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(key))
	})

	It("rejects an existing key that is too short", func() {
		ns := newNamespace()
		Expect(k8sClient.Create(suiteCtx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: signingSecretName},
			Data:       map[string][]byte{signingKeyDataKey: []byte("short")},
		})).To(Succeed())

		_, err := EnsureSigningKey(suiteCtx, k8sClient, ns, signingSecretName)
		Expect(err).To(MatchError(ContainSubstring("at least")))
	})
})
