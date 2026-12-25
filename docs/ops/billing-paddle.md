# Connecting Paddle (sandbox first)

How to turn on paid plans (ADR-0019). Do it in the sandbox first; live uses the same steps with live keys, an approved domain and `PADDLE_ENVIRONMENT=production`.

## 1. In Paddle (sandbox dashboard)

1. **API key** (Developer tools → Authentication): create a key with write access to transactions, subscriptions, customers, customer portal sessions and prices. Sandbox keys start with `pdl_sdbx_apikey_`.
2. **Client-side token** (same page): create one for the customer console. It is public by design (it goes in the browser).
3. **Products and prices** (Catalog): create one product per paid plan (Starter, Pro, Business) with a monthly recurring USD price matching the plan's version (9, 29, 99). Note each price ID (`pri_…`).
4. **Default payment link** (Checkout → Checkout settings): the customer console's checkout page, `https://<console host>/checkout`. Paddle refuses `localhost`; locally, use a tunnel to `127.0.0.1:3000` (for example `cloudflared tunnel --url http://127.0.0.1:3000`) and use its https address.
5. **Notification destination** (Developer tools → Notifications): URL `https://<console host>/api/v1/billing/paddle/webhook` (the console proxies `/api` to customer-api), events `subscription.*`, `transaction.*`, `adjustment.*`. Copy its secret key.

## 2. In PatchPilot

Backend (customer-api and the worker; `make run-customer` and `make run-worker` read them from the environment):

```
PADDLE_ENVIRONMENT=sandbox
PADDLE_API_KEY=pdl_sdbx_apikey_...
PADDLE_WEBHOOK_SECRET=pdl_ntfset_...
```

Customer console (`src/customer/.env.local` in patchpilot-FE):

```
NEXT_PUBLIC_PADDLE_ENVIRONMENT=sandbox
NEXT_PUBLIC_PADDLE_CLIENT_TOKEN=test_...
```

Attach each price to its plan version: staff console → Finance → Plan versions → Paddle price → Set (billing staff). A price is set once per version.

## 3. Check it

1. Billing page → Choose Pro → Paddle's checkout opens on `/checkout`. Pay with a [sandbox test card](https://developer.paddle.com/concepts/payment-methods/credit-debit-card#test-payment-method).
2. Within a minute the plan shows Pro (the worker applied `subscription.created`). Staff Finance lists the subscription.
3. Then run the gate's other cases: switch plan, cancel in the portal, a failed payment (Paddle's declining test card), a refund from the Paddle dashboard, and a renewal (Paddle's simulation tools).

Without the keys, billing pages still work and choosing a plan says checkout isn't connected.
