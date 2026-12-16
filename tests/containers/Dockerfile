FROM golang:1.26.9-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends python3 ffmpeg fonts-dejavu-core ca-certificates unzip && rm -rf /var/lib/apt/lists/*
ENV GOWORK=off CGO_ENABLED=0 PYTHONDONTWRITEBYTECODE=1 GOFLAGS=-mod=readonly
COPY core/go.mod core/go.sum /dependency-inputs/core/
RUN cd /dependency-inputs/core && go mod download
COPY app/go.mod app/go.sum /dependency-inputs/app/
RUN cd /dependency-inputs/app && go mod download
WORKDIR /source
