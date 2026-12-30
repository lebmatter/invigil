# Public & Paid Exams

By default only the candidates you add can sit an exam. A public exam lets
people register themselves.

## Making an exam public

Turn on the **Public exam** switch in the header of the exam's editor, next to
the close button. Its schedules then appear at `/open-exams`, grouped by month,
and anyone can pick a date and register.

Add a description and an **exam image** on the exam; both show on its card.

## Letting people sign up

Registering needs an account. To let people create their own, turn on
**Admin > Settings > Sign-up**. `/signup` then makes a candidate account and
emails a link to choose a password, so the address has to be real.

**Allowed email domains** in the same settings limits who can sign up. With
[single sign-on](/features/users-roles#single-sign-on), **Create candidate
accounts on first sign-in** does the same for your identity provider.

## Charging a fee

Paid exams use Razorpay's hosted checkout.

1. Enter the Razorpay key ID and key secret in **Admin > Settings > Online
   payments**, or set `INVIGIL_PAYMENTS__KEY_ID` and
   `INVIGIL_PAYMENTS__KEY_SECRET`.
2. Make the exam public, then on its **Payment** tab tick **Require payment to
   register** and set the price in ₹.

Candidates pay on the registration page and are registered once the payment
succeeds. Card details go to Razorpay and never reach your server.

**Admin > Payments** lists the orders. An order left at *Created* was opened
but never paid. Each order has a page, `/admin/payments/<id>`, linking to its
candidate, exam, schedule and the submission it paid for; its **Their orders**
tab lists every order the same candidate opened for that schedule, so a failed
try and the payment that followed are side by side. Refunds and settlements
are made in the Razorpay dashboard.

Without keys, a paid exam shows that online payment is not available.
