package storage

import "context"

type PutObjectInput struct {
	Key         string
	Content     []byte
	ContentType string
	Metadata    map[string]string
}

type Object struct {
	Content     []byte
	ContentType string
	Metadata    map[string]string
}

type Store interface {
	Put(ctx context.Context, input PutObjectInput) error
	Get(ctx context.Context, key string) (Object, error)
}
