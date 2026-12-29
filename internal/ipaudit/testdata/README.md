Fixtures for the ipaudit tests. Each folder is one exit; index.json maps a URL to its status, Location and body file. A URL missing from index.json answers as a network error, so the source is skipped.

- aws-oregon: recorded on 2026-12-29 from the build container's own exit (AWS us-west-2) with `Auditor.Audit` and a recording fetcher; addresses rewritten to 198.51.100.0/24, large pages cut to the excerpt the checks read. ipapi.is and IPPure did not answer from that exit, so they are absent.
- The other scenarios (pseudo-residential, burnt residential, clean datacenter, blocked AI, nothing answers) are written inline in the tests after each source's documented answer.
