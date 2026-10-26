package config

import "testing"

func TestCheckStorage(t *testing.T) {
	tests := []struct {
		name     string
		cfg      Config
		kService string
		wantErr  bool
	}{
		{"local on a laptop", Config{StorageBackend: StorageLocal}, "", false},
		{"local on Cloud Run is refused", Config{StorageBackend: StorageLocal}, "backend", true},
		{"gcs with bucket", Config{StorageBackend: StorageGCS, GCSBucket: "b"}, "backend", false},
		{"gcs without bucket", Config{StorageBackend: StorageGCS}, "", true},
		{"unknown backend", Config{StorageBackend: "s3"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkStorage(tt.cfg, tt.kService)
			if (err != nil) != tt.wantErr {
				t.Errorf("checkStorage: err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
