# Compiler image for the swarmgo binary.
#
# Build it:
#   docker build -t swarmgo-builder .
#
# Compile with src/ and dist/ mounted:
#   docker run --rm -v "$PWD/src:/src" -v "$PWD/dist:/dist" swarmgo-builder
#
# The default command runs the full gates (gofmt, vet, test) and writes
# /dist/swarmgo. Pass build, test, or vet to run one step only.
# GOOS/GOARCH are honored, e.g. -e GOOS=windows builds swarmgo.exe.
FROM golang:1.26-bookworm
WORKDIR /src
COPY build.sh /usr/local/bin/build.sh
RUN chmod +x /usr/local/bin/build.sh
ENTRYPOINT ["/usr/local/bin/build.sh"]
CMD ["all"]
