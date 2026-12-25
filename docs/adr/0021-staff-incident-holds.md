# ADR-0021: Staff incident holds (P9.2)

Status: Proposed 2026-12-25, for the P9 gate review.
Date: 2026-12-25

## Context

P9 asks for incident containment from the staff app. PatchPilot's trust model (ADR-0005) means the server can never publish, sign or withdraw: a withdraw is a signed deployment step made with the customer's deployment key. What the server can do without a signature is stop offering a deployment to installations that don't have it yet, which is what a customer's pause already does (ADR-0015). Customers can resume their own pause at any time, so a containment action needs to stick until PatchPilot releases it.

## Decision

1. **A hold is an emergency pause by staff.** Staff with the security or operations role place a hold on one active deployment with a reason (10 to 500 characters). The deployment moves to `paused` in the same transaction; delivery then offers it to no new installation. Nothing is signed and nothing on devices changes.
2. **Customers can't resume a held deployment.** While a hold is open, `ResumeDeployment` is refused with the reason and the staff member's name. Customers still withdraw with their own signed step, sign new steps and roll back: a hold never blocks making things safer.
3. **Only security staff release, and release doesn't resume.** Releasing closes the hold with a note; the deployment stays paused until the customer resumes it.
4. **admin-api gets no general write access.** Holding and releasing go through two `SECURITY DEFINER` functions owned by the migration role and executable only by `pp_admin_api`. Each checks the deployment's state, moves it, records the hold and writes the organization's audit event in one statement. admin-api holds no `UPDATE` on `deployments` and no tenant `INSERT` beyond these functions and the support-view audit row (ADR-0020).
5. **Visible on both sides.** `deployment_holds` keeps who held, why, when, and who released with a note. Staff list open holds across organizations by ID. Customers see an open hold on the deployment (who and why) and in their audit log (`deployment.hold`, `deployment.release`, actor `system`).
6. **Not in scope.** Blocking an update everywhere it is deployed, and server-side withdraw. A held deployment's existing installations keep the update; pulling it back needs the customer's signed withdraw, which the hold message asks for when the reason calls for it.

## Consequences

- Containment works without any customer key, and never bypasses the signing model.
- A hold is a strong action: only two roles place it, only security releases it, and both sides see it.
- Staff need the organization and deployment IDs; they come from the customer, a support view (ADR-0020) or an alert.

## Tests (P9 gate)

Integration: billing or support staff can't hold (audited); a reason under 10 characters is refused; holding a paused or withdrawn deployment is refused; after a hold, delivery offers nothing to a new installation, the customer's resume is refused naming the hold, and the customer can still withdraw; operations can't release, security can; after release the deployment is still paused and the customer can resume; both audit logs record hold and release; admin-api still can't `UPDATE deployments` directly.
