# PagePilot Video Autopilot

A new owner-only add-on at **AI Agent → Video Autopilot**. The previous Product Launch, Business OS, Video Studio, AutoPost source importer, scheduled posts, CRM and Sales Agent are unchanged. Autopilot does not scrape videos from other creators.

## Setup

1. Enable AI Agent and real publishing using the existing in-app runtime switchboard, then enable the workspace's Agent profile.
2. Choose a published storefront, all eligible products (or a fixed selection of up to 100), first run and frequency (8/12/24/48 hours). Eligible products are active, in stock or unlimited stock, and have an image or video poster.
3. Choose up to eight specific destinations. Authorize the plan once with the displayed agreement. It remains off until explicitly approved; editing or restarting requires a new approval. A slot generates **one** new video and AI-written caption; channels share that video, while Facebook and YouTube descriptions include a tracked product link. Instagram and TikTok captions are available in the history.
4. The default video is a 12-second, portrait 720×1280 H.264 MP4, made using actual product images, title and neutral calls to action, without backing music. Optional Gemini creates a new motion scene from the product reference (paid provider, may change product appearance), with the generated photo montage as fallback. The normal Agent AI key/model, FFmpeg and public R2/S3 bucket are required. Tokens and customer information are never provided to the creative model.
5. Watch each channel's state. **Submitted** means the platform returned a video ID; it does not guarantee public availability. Facebook and YouTube are checked up to twelve times for processing and visibility. Private/unlisted YouTube results are distinguished from public posts. Instagram is marked published after its media_publish call returns the media ID. TikTok draft delivery is not a public post. Uncertain submissions require checking the real platform; never submit automatically again on an ambiguous failure.

## Platform requirements

- **Facebook**: reuse PagePilot's Fanpage connection with a Page Access Token granting `pages_manage_posts`, and required Page read permissions. Update the existing token using Fanpage → Connect/sync if necessary. Publishes a normal Page video using Graph Video API, not the separate Facebook Reels API.
- **Instagram**: professional account linked to selected Facebook Page; Meta app must have publishing permissions, including `instagram_basic`, `instagram_content_publish` and appropriate Page permissions/approved access. Refresh the existing Page token with those grants, use **Kiểm tra Instagram** to discover the actual account, then select it. Instagram uses Reels media container, status polling, then media_publish. No arbitrary Instagram account ID is accepted.
- **YouTube**: configure a web OAuth client and enable YouTube Data API v3; allow the client scopes `youtube.upload` and `youtube.readonly`. Use a real approved account. In the module connect the intended channel, review and explicitly choose public/unlisted/private, confirm non-kids content and YouTube terms before approving the plan. Vertical short videos are uploaded through `videos.insert`; classification as a Short and visibility are controlled by YouTube. Synthetic AI video is disclosed through the video status metadata. Reconnecting creates a new connection version, so old plans cannot publish to the newly connected account until reapproved.
- **TikTok**: auto-create the video, then optionally upload **as a draft to the creator's TikTok inbox**, via approved Content Posting API `video.upload` and Login Kit `user.info.basic`. For inbox uploads the user finishes the post in TikTok. For Direct Post choose **Cấp quyền đăng trực tiếp** to request `video.publish` with `user.info.basic`. Approve the updated plan. In History, select **Xem và đăng TikTok** within seven days of a run. Review the exact clip, edit the caption, choose visibility, interactions, commercial disclosure and consent before sending. No unattended public posting. Unreviewed clients are limited to private posts. This flow uses the configured verified prefix, plus FFprobe for duration checks. The photo-based TikTok variant uses 3 seconds per photo and omits the overlay. Other channels retain their original video. Without app approval/connection choose export, download the MP4, copy caption and post manually. For automatic draft upload the R2/S3 public URL must belong to a URL prefix verified in TikTok Developer Portal. The plan's TikTok destination is bound to the actual authorized account. For inbox uploads the caption remains in PagePilot. Direct Post sends the edited caption. Reconnecting replaces the current TikTok authorization and requires reapproving the plan.

Server-side app registration is a one-time deployment setup; the schedule, account consent, plan approval and pause are managed within PagePilot. Do not copy tokens into the repository.

| Environment variable | Meaning |
|---|---|
| SOCIAL_YOUTUBE_CLIENT_ID | OAuth web client ID |
| SOCIAL_YOUTUBE_CLIENT_SECRET | OAuth web client secret |
| SOCIAL_YOUTUBE_REDIRECT_URL | HTTPS backend callback, ending `/api/v1/social-video/youtube/callback` |
| SOCIAL_TIKTOK_CLIENT_KEY | TikTok app client key |
| SOCIAL_TIKTOK_CLIENT_SECRET | TikTok app secret |
| SOCIAL_TIKTOK_REDIRECT_URL | HTTPS backend callback, ending `/api/v1/social-video/tiktok/callback` |
| SOCIAL_TIKTOK_VERIFIED_PREFIX | Verified HTTPS URL prefix covering the R2/S3 public `agent/` asset paths |

Add the exact callback URLs to the developer portals. Without credentials, connection buttons are disabled/hidden; Facebook/Instagram and TikTok local export remain available subject to their prerequisites. Do not disable existing security controls or paste user passwords.

## Operational safety

- Durable database jobs and per-destination states; one plan/workspace, one product/slot, rotating in ID order. Requested slots are in UTC with the browser's local time shown. Generation starts at the slot; actual delivery follows rendering and provider processing.
- Existing rolling AI quota and optional Business OS estimated budget are enforced together with other Agent workloads. One unfinished video run at a time. Missed slots older than one hour are skipped; no burst catch-up. Free Render sleep, provider delays or API quotas can prevent exact timing; production requires reliable always-on compute for reliable schedules.
- Workspace/account/feature/profile, rule revision, product existence, stock/content fingerprint, media validity and live-publish switch are checked again before external submissions. Pause cancels unsubmitted work; requests already sent cannot be recalled. Product data changes invalidate the video.
- No blind retries after unknown provider outcomes, worker restarts during a submission mark it uncertain. Bounded status polling only after a provider ID is stored. Media generation never falls back to a text post. OAuth refresh credentials encrypted using the existing encryption helper and not serialized to UI.
- The owner can change or disconnect accounts and pause; disconnecting removes the local credential, not the existing videos or the provider's full account grant. Revoke app access in the provider settings as needed.
- TikTok draft delivery and YouTube/Meta public availability depend on platform review/authorization; production acceptance is not inferred from mocked tests.

## Test

Run the ordinary Go suite and web typecheck/build/i18n check. Use a disposable PostgreSQL database ending in `_test` for the targeted `TestSocialVideoFlow`; it uses a local mock object store, real FFmpeg, fake AI/OAuth/Meta/YouTube/TikTok transport, never live posts. It checks plan approval, isolation, replay protection, concurrency, rotation, upload payloads, status polling and pause.
