FROM golang:1.22 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/recipeapi ./cmd/recipeapi


# Runtime stage
FROM gcr.io/distroless/base-debian12
COPY --from=build /out/recipeapi /app/recipeapi
EXPOSE 8000
USER nonroot:nonroot
ENTRYPOINT ["/app/recipeapi"]