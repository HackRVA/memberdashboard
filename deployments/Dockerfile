FROM node:20.19.5 as frontend-build

WORKDIR /app

COPY ./web/package.json ./web/package-lock.json /app/

RUN npm ci

COPY ./web /app
# compile and bundle typescript
RUN npm run build

FROM golang:1.26.11 as backend-build

WORKDIR /membership
COPY . .
# copy ui files so that we can embed frontend into the binary
COPY --from=frontend-build /app/dist/ /membership/web/dist

RUN go test -v ./...

RUN go mod vendor

RUN go build -o server -ldflags "-X github.com/HackRVA/memberserver/transport/http/v1.GitCommit=$(git rev-parse --short HEAD)" .

# copy from build environments
FROM golang:1.26.11

WORKDIR /app

COPY --from=backend-build /membership/server .
COPY --from=backend-build /membership/templates ./templates

ENTRYPOINT [ "./server" ]
