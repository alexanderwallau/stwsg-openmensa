# stwsg-openmensa

An [OpenMensa](https://openmensa.org/) compatible menu server for the Studierendenwerk Siegen.

Use `--cache-dir /path/to/cache` to retain fetched menus across restarts. The
NixOS module and Docker image enable this by default using
`/var/lib/stwsg-openmensa`; Docker Compose stores it in the named
`stwsg-openmensa-cache` volume.
