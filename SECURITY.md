# Security

This code is public on purpose. Its safety rests on secrets kept outside the
repository, never on nobody reading it.

## What stays out of the repository

Tokens, panel passwords, the owner's id, wallet details and everyone's data live
in environment variables and in the data folder, and `.gitignore` covers them.

## How the service defends itself

| Threat | Defence |
| --- | --- |
| Fake "I paid" notice | HMAC signature checked before anything runs, compared in constant time |
| Paying a lower price | The server computes every price; clients only send a plan code |
| One payment counted twice | Each charge id is recorded and accepted once |
| Double tap on a purchase or trial | One lock per person around the whole operation |
| Reading someone's key from the Mini App | Identity comes only from Telegram's signed data, refused after 24 hours |
| Touching another person's device | Devices are looked up inside the caller's own record |
| Guessing a subscription or gift link | 130 bits of randomness from `crypto/rand` |
| Reusing a gift link | The code is removed atomically on first use |
| Abusing referrals | Rewards only on real money, always below the amount paid, referrer fixed at first contact |
| Markup in names | All values are escaped before reaching Telegram or a page |
| Hammering the site | Per address rate limits, request size caps and timeouts |
| Look-alike panel | Certificate pinning for panels without a domain |
| Secret paths in error text | Panel errors have their URLs removed before logging |
| Half written data | Files are replaced atomically and readable only by the owner |

## Reporting a problem

Write to the support account in the bot. Please do not open a public issue for
a vulnerability.
