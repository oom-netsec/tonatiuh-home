package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
)

func TestDeploymentsInAuditLog(t *testing.T) {
	ctx := context.Background()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	bit := auditlog.New(b, "", time.Now)
	for _, v := range []string{"1.0 a", "1.0 a", "1.1 b", "1.0 a"} { // la última es una vuelta atrás
		if err := recordDeployment(ctx, b, bit, v); err != nil {
			t.Fatal(err)
		}
	}
	p, err := bit.Page(ctx, 0, 10)
	if err != nil || len(p) != 3 || *p[0].Before != "1.1 b" || *p[0].After != "1.0 a" || p[2].Before != nil {
		t.Fatalf("%+v %v", p, err)
	}
}
