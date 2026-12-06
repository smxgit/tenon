package release

import (
	"fmt"
	"strings"

	"github.com/smxgit/tenon/internal/project"
)

// Dockerfile is a Dockerfile that builds the image of tenon release from
// the binaries in dist/, for teams that keep their own docker chain. On
// scratch it copies dist/rootfs, the files the image needs besides the
// binary.
func Dockerfile(name string, img project.Image) []byte {
	var b strings.Builder
	var platforms []string
	for _, t := range img.Platforms {
		platforms = append(platforms, t.String())
	}
	fmt.Fprintf(&b, "# Written by tenon release: the image of dist/image, built by docker from\n")
	fmt.Fprintf(&b, "# the binaries of this directory.\n#\n")
	fmt.Fprintf(&b, "#   docker buildx build --platform %s -t %s dist/\n\n", strings.Join(platforms, ","), img.Repository)
	fmt.Fprintf(&b, "FROM %s\n", img.Base)
	b.WriteString("ARG TARGETOS TARGETARCH TARGETVARIANT\n")
	scratch := img.Base == "scratch"
	if scratch {
		b.WriteString("COPY rootfs/ /\n")
		b.WriteString("COPY --chown=65532:65532 rootfs/data/ /data/\n")
	}
	fmt.Fprintf(&b, "COPY ${TARGETOS}_${TARGETARCH}${TARGETVARIANT:+_${TARGETVARIANT}}/%s /app/%s\n", name, name)
	b.WriteString("USER 65532:65532\n")
	b.WriteString("ENV TENON_PROFILE=prod\n")
	if scratch {
		b.WriteString("WORKDIR /data\n")
	}
	b.WriteString("EXPOSE 8080\n")
	fmt.Fprintf(&b, "ENTRYPOINT [\"/app/%s\"]\n", name)
	return []byte(b.String())
}
