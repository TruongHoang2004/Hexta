#!/bin/sh
# Local S3 gateway setup for compose.media.local.yml: creates the media bucket and the browser CORS rule the Desk
# needs to PUT uploads to presigned URLs. Idempotent (409 BucketAlreadyOwnedByYou is fine). Local credentials only.
set -eu
endpoint=http://s3.localhost:59000
bucket=hexta-media

s3() {
    # curl resolves *.localhost to loopback itself: connect to the s3 service while signing for s3.localhost.
    curl -sS -o /dev/null -w '%{http_code}' --connect-to s3.localhost:59000:s3:59000 \
        --aws-sigv4 aws:amz:auto:s3 --user "hexta-local:local-s3-only-secret" "$@"
}

code=$(s3 -X PUT "$endpoint/$bucket")
echo "bucket: $code"
case "$code" in 200|409) ;; *) exit 1 ;; esac

cors='<CORSConfiguration><CORSRule><AllowedOrigin>http://localhost:3000</AllowedOrigin><AllowedMethod>PUT</AllowedMethod><AllowedMethod>GET</AllowedMethod><AllowedMethod>HEAD</AllowedMethod><AllowedHeader>*</AllowedHeader><ExposeHeader>ETag</ExposeHeader><MaxAgeSeconds>3600</MaxAgeSeconds></CORSRule></CORSConfiguration>'
md5=$(printf '%s' "$cors" | md5sum | cut -d' ' -f1 | xxd -r -p | base64)
code=$(s3 -X PUT "$endpoint/$bucket?cors" -H "Content-MD5: $md5" -H "Content-Type: application/xml" --data-binary "$cors")
echo "cors: $code"
test "$code" = 200
