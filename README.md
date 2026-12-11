# Docker images updater

Just a small program to update a list of docker images and restart the services that are using these.

Written in Go for Linux.

Prepare:
```shell
cp images.dist.json images.json
``` 

Fill out the json file.
```json
{
  "NAME": {
    "folder": "./registry",
    "images": [
      "registry:3",
      "joxit/docker-registry-ui:2"
    ]
  },
  "dawarich": {
    "folder": "dawarich",
    "images": [
      "redis:8-alpine",
      "postgis/postgis:17-3.5-alpine",
      "freikin/dawarich:latest"
    ],
    "docker": {
      "up": ["-f compose.prod.yaml"],
      "down": ["-f compose.prod.yaml"]
    }
  }
}
```

The key ```docker``` holds alist of string that are used for up and/or down of the _docker compose_ command. 

The program fill take _images.json_ as a default input file. You can pass a custom one by ```docker-update -f your-file.json```