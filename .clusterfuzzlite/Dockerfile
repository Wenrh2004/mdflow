FROM gcr.io/oss-fuzz-base/base-builder-go

# Let Go fetch the pinned toolchain while preserving the builder's environment.
ENV GOTOOLCHAIN=go1.26.0
RUN go version

COPY . $SRC/mdflow
WORKDIR $SRC/mdflow
COPY .clusterfuzzlite/build.sh $SRC/build.sh
