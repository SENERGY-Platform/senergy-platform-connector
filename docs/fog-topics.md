# Fog topics

Fog gateways and the analytics flow engine exchange analytics messages over the
cloud broker under the prefix `fog/` (`FOG_HANDLER_TOPIC_PREFIX`). The handler in
`lib/handler/fog` decides who may use which of these topics and forwards
operator results from gateways to Kafka.

## Applies when

You change the fog handler or its configuration, or a fog gateway's operator
results do not arrive in Kafka. The rules below hold from v0.8.0; the user
binding and the fixed upstream targets came with v0.7.16, the pipeline check
with v0.8.0. Before v0.7.16 the handler accepted every `fog/` topic from every
user.

**Not this if** the result never reaches the broker at all, or the gateway
publishes somewhere other than `fog/`. Then the handler is not involved; check
the gateway's connection and the fog connector there.

## Who may use which topic

The admin client (`AUTH_CLIENT_ID`) never reaches the handler: the webhooks
accept its publishes and subscribes before any handler runs, so nothing it
publishes on the upstream path is forwarded to Kafka. Users whose token carries
the realm role `admin` go through the handler and may publish and subscribe to
every `fog/` topic. For every other user:

| Topic | Subscribe | Publish |
|---|---|---|
| `fog/analytics/<own user id>/...` | yes | yes |
| `fog/analytics/<other user id>/...`, or a wildcard on the user level | no | no |
| `fog/analytics/upstream/messages/<target>` | no | only if the target and the pipeline check pass, see below |
| any other `fog/` topic | no | no |

The user id comes from the user's token, not from the client id.

## Upstream: from a gateway into Kafka

A publish to `fog/analytics/upstream/messages/<target>` is produced by the
connector to the Kafka topic `<target>`, with `operator_id` from the payload as
key. The connector writes with its own Kafka rights, so the target is checked
for every publisher, users with the admin role included: it has to be exactly one topic level
matching `analytics-[A-Za-z0-9._-]{1,239}`. Platform topics such as `devices`
are not reachable.

All users of an operator share its topic `analytics-<operator name>`; its
consumers tell the pipelines apart by `pipeline_id` alone. So for a user
without the admin role the payload must also carry `pipeline_id`, and
permissions-v2 must grant that user the right `FOG_PIPELINE_PERMISSION` (default
`x`) on the resource `<pipeline_id>` of the topic `analytics-pipelines`. The
analytics pipeline service gives the owner of a pipeline `r`, `w`, `x` and `a`.
A pipeline shared only with `r` does not pass with the default.

Allowed checks are cached per user and pipeline for
`FOG_PIPELINE_CHECK_CACHE_DURATION` (default `10m`, `0s` turns the cache off).
Denials and errors are not cached: a newly created or newly shared pipeline
works at once, a withdrawn right is noticed after the cache duration at the
latest.

## What a rejection looks like

- **Rejected publish:** the broker redirects the message to `ignored/<topic>`.
  The connector logs `WARNING: send ignore redirect: <topic> <reason>` and sends
  the client an error `ignore message to <topic>: <reason>`. The reasons are:
  - `upstream target is no analytics operator topic: "<target>"`
  - `upstream message without pipeline_id`
  - `pipeline of the upstream message is not accessible by the user: "<pipeline id>"`
  - `fog topic is not accessible by the user`, for a foreign or unknown topic
- **Failed pipeline check:** if permissions-v2 does not answer within 5 s, the
  publish fails with an error instead of a redirect, and the client gets no
  error message.
- **Rejected subscribe:** only the topic in question is refused, the rest of the
  SUBSCRIBE goes through. The connector logs nothing for it. Some clients report
  a refused subscription as successful, so a gateway may look subscribed and
  still receive nothing.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `FOG_HANDLER_TOPIC_PREFIX` | `fog/` | prefix the handler is responsible for |
| `FOG_PIPELINE_PERMISSION` | `x` | permissions-v2 rights a user needs on the pipeline, as a string such as `x` or `rx` |
| `FOG_PIPELINE_CHECK_CACHE_DURATION` | `10m` | how long an allowed check is reused |
