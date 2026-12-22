package fetcher

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	minSigningKeyBytes = 32
	signingKeyDataKey  = "signing-key"
)

// EnsureSigningKey returns the download-URL signing key from the named Secret, creating the Secret with a
// random key on first start. The fetcher owns the key, so GitOps tools never render or rotate it.
func EnsureSigningKey(ctx context.Context, c client.Client, namespace, name string) ([]byte, error) {
	key, err := readSigningKey(ctx, c, namespace, name)
	if !apierrors.IsNotFound(err) {
		return key, err
	}
	generated, err := randomKey()
	if err != nil {
		return nil, err
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      name,
			Labels:    map[string]string{"app.kubernetes.io/component": "fetcher"},
		},
		Data: map[string][]byte{signingKeyDataKey: generated},
	}
	if err := c.Create(ctx, secret); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return readSigningKey(ctx, c, namespace, name)
		}
		return nil, fmt.Errorf("create signing key Secret %s/%s: %w", namespace, name, err)
	}
	return generated, nil
}

func readSigningKey(ctx context.Context, c client.Client, namespace, name string) ([]byte, error) {
	secret := &corev1.Secret{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, secret); err != nil {
		return nil, err
	}
	key := secret.Data[signingKeyDataKey]
	if len(key) < minSigningKeyBytes {
		return nil, fmt.Errorf("signing key in Secret %s/%s is %d bytes, need at least %d",
			namespace, name, len(key), minSigningKeyBytes)
	}
	return key, nil
}

func randomKey() ([]byte, error) {
	raw := make([]byte, 48)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	encoded := make([]byte, base64.RawURLEncoding.EncodedLen(len(raw)))
	base64.RawURLEncoding.Encode(encoded, raw)
	return encoded, nil
}
