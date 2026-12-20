# Maintainerr for Silo

An admin-only Silo plugin for reviewing and removing individual movies and whole shows. Optional automatic cleanup runs through Silo scheduled tasks.

## Install

`https://raw.githubusercontent.com/swiizyy/silo-maintainerr/main/catalog.json`

1. Add the custom repository URL below in Silo plugin administration and install community.maintainerr. This is an unsigned test release. Alternatively, upload the [release ZIP](https://github.com/swiizyy/silo-maintainerr/releases/tag/v0.6.0) matching the **Silo server** OS and CPU in Silo's plugin administration. For Docker, use the container platform. Enable the plugin.
2. In Server connections, enter an admin account API key with read access to the v2 admin catalog and playback history. Configure Radarr, Sonarr, or both with their base URLs and API keys. Use addresses reachable from Silo, including any reverse proxy prefix but omitting the API path. Prefer HTTPS. The Arr keys allow destructive writes.
3. Save settings and open Maintainerr in admin navigation. Filter by title, media type or playback. Choose All titles to find unwanted media with playback.
4. Review the Arr title and path. Typing DELETE and submitting removes the Arr record and requests file deletion for everyone, including every season for a series. Treat this as permanent. No import exclusion is created. Other automation may re-add titles. Refresh or rescan Silo after deletion.

## SDK discovery

Maintainerr discovers the internal Silo address, libraries, recent additions and related extensions using the runtime SDK. If the internal address is unavailable it checks the API listener, then the server’s public HTTPS URL, then a previously saved address. The SDK does not expose other extensions’ keys, complete playback history or the episode relationships required for safe cleanup. The admin API remains the source for matching and retention. Discovery metadata alone never triggers deletion.

Existing rules stay in the retention settings. Edit them through the Maintainerr entry in the extension menu. Keep the deletion field empty for preview.

## Scheduled cleanup

### Native Silo rules

In the installed extension settings, use **Règles de nettoyage**. Enable **Films** or **Séries**, select playback status, choose the inactivity period. The defaults are never played for 90 days (movies) or 180 days (shows). Both switches start off. **Limite commune** caps each task run at 1–5 titles across both editors. Save the settings.

Native and advanced rules are independent. Any matching rule qualifies a title once. Global exclusions override every rule, including manual removal. If deletion is already enabled, saved changes apply to the next task run. Clear Scheduled deletion before experimenting.

### Protect titles

Open **Maintainerr → Gérer les exclusions**. Search the Silo catalog by title or year, filter by media type, select titles and choose **Enregistrer les exclusions**. Saving reloads the page. Save advanced rule drafts separately first. Use **Titres protégés uniquement** to review selections. Uncheck and save to release titles after confirmation.

Movies use TMDB and shows use TVDB automatically. Unmatched titles without those IDs cannot be selected or deleted. Titles sharing an external ID of the same kind share protection. Old exclusions are imported even from disabled rules and persist independently. Missing titles remain listed. Poster availability depends on Silo.

### Visual rule builder

1. Open **Maintainerr → Advanced rules**. Existing rules appear automatically. Select **Add rule** or **Duplicate** to start a new one.
2. Choose **Movies** or **Shows**, playback history and the number of inactive days. Optionally enter part of a title.
3. Select **Preview matches** to check the draft against the library. Preview leaves the saved schedule unchanged. If automatic deletion is already on, the old rules remain active until you save.
4. Choose **Save rules** to persist your changes in Silo. To edit, change a card and save again. **Remove** takes a card out of the draft. Removing every card and saving clears only advanced rules. Saving never starts a cleanup run.
5. For a first run, leave **Scheduled deletion** blank in the plugin’s **Automatic cleanup** settings. Saving rules preserves this setting.

### How matches work

- A title qualifies after the specified number of full 24-hour days (1–36500) since the most recent Silo addition or recorded playback end across all profiles. For shows, adding or playing any catalogued episode resets the clock for the entire show. Missing timestamps on relevant records prevent automatic deletion.
- Use **Any history** for all titles, **Never played** for no attributed sessions, or **Previously played** for at least one session. **Title contains** matches a case-insensitive substring. Rules combine with OR. Protected titles must be explicitly released before removal.
- Open Maintainerr and select **Only rule matches**. Check the titles and dates. Run **Maintainerr cleanup** from Silo scheduled tasks to preview the first alphabetical matches up to the configured limit. The default schedule is daily at 03:17 server time. Change it in Silo.
- To authorize permanent deletion, enter exactly **DELETE** in **Scheduled deletion** and save. Scheduled and manually triggered task runs can now remove up to five titles each, including entire series. Each is rescanned before removal. Clear the field to return to preview or disable both native rules and clear advanced rules to disable scanning. Failed runs can leave earlier removals completed.
- Ensure history retention covers your threshold. Expired history can qualify a watched title for deletion. The plugin cannot detect active streams absent from playback history. Schedule during quiet hours. The rules use Silo timestamps, so replacing files under an existing title may not restart the timer.

## Coverage and limits

Only unique Silo and Arr matches appear in cleanup results. Movies use TMDB IDs and shows use TVDB IDs. No title matching or direct filesystem access. Any attributed Silo playback attempt counts, even if incomplete. An episode counts for its current parent series. Missing history, removed episodes, unattributed sessions and manually marked watched states can leave titles classified as having no recorded playback.

Each review submission rescans the catalog and history and checks the Arr record again. Changes to the match, path or playback classification invalidate confirmation. These checks and deletion are separate API requests. Concurrent changes remain possible. Large libraries can exceed host timeouts. After a timeout check Arr before retrying.

## Development

Use Go 1.27.3 or later and Python 3 for packaging.

    go test ./...
    sh package.sh linux amd64
    sh package.sh linux arm64

Archives are written to dist/. Run sh package.sh without arguments for the local platform. Tests use disposable mock endpoints. Validate against a separate test library before production use.

[SDK](https://github.com/Silo-Server/silo-plugin-sdk) · [Silo API](https://github.com/Silo-Server/silo-server/blob/main/contracts/api/v2/openapi.json) · [Radarr API](https://radarr.video/docs/api/) · [Sonarr API](https://sonarr.tv/docs/api/)
