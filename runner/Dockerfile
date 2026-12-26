# syntax=docker/dockerfile:1.7
#
# What runs the Python of the transforms, in an image of its own: only who wants it needs it.
#
#   docker build -t mad-runner:latest runner

FROM golang:1.27-trixie AS build

WORKDIR /build
COPY go.mod ./
COPY main.go ./
COPY box ./box
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/mad-runner . \
 && CGO_ENABLED=0 go test -c -o /out/box.test ./box

# --------------------------------------------------------------- the image
FROM python:3.13-slim-trixie AS runner

COPY requirements.txt /opt/runner/
RUN pip install --no-cache-dir --no-compile --only-binary :all: -r /opt/runner/requirements.txt \
 && python -m compileall -q /usr/local/lib/python3.13 \
 && pip uninstall -y -q pip \
 && find / -xdev -perm /6000 -type f -exec chmod a-s {} +
COPY job.py /opt/runner/job.py
COPY --from=build /out/mad-runner /usr/bin/mad-runner
# The server, which is user 10001, enters it to ask. Whoever runs a code is neither of them.
RUN install -d -o root -g 10001 -m 750 /run/mad-runner
VOLUME /run/mad-runner
ENTRYPOINT ["mad-runner"]

# ------------------------------------------- the same image, with its tests
FROM runner AS test

COPY --from=build /out/box.test /usr/bin/
ENTRYPOINT ["box.test"]

FROM runner
