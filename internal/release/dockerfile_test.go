package release

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

func TestDockerfile(t *testing.T) {
	img := project.Image{Repository: "ghcr.io/acme/shop", Base: "scratch"}
	got := string(Dockerfile("shop", img))
	for _, want := range []string{
		"FROM scratch\n",
		"ARG TARGETOS TARGETARCH TARGETVARIANT\n",
		"COPY rootfs/ /\n",
		"COPY --chown=65532:65532 rootfs/data/ /data/\n",
		"COPY ${TARGETOS}_${TARGETARCH}${TARGETVARIANT:+_${TARGETVARIANT}}/shop /app/shop\n",
		"USER 65532:65532\n",
		"ENV TENON_PROFILE=prod\n",
		"WORKDIR /data\n",
		"EXPOSE 8080\n",
		`ENTRYPOINT ["/app/shop"]` + "\n",
		"docker buildx build --platform",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Dockerfile lacks %q:\n%s", want, got)
		}
	}
	img.Base = "gcr.io/distroless/static-debian12:nonroot"
	got = string(Dockerfile("shop", img))
	if !strings.Contains(got, "FROM gcr.io/distroless/static-debian12:nonroot\n") || strings.Contains(got, "rootfs") || strings.Contains(got, "WORKDIR") {
		t.Errorf("Dockerfile on a base:\n%s", got)
	}
}
