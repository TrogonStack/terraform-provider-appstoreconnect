# appstoreconnect_submit_event_review

Use only through an explicit Terraform action invocation. Supply app_id, event_id, version_id and build_id for a processed iOS build already attached to an editable version. The action creates a submission and submits only after re-reading both items. No unrelated item is allowed.

After an ambiguous error inspect the submission on Apple before retrying. To resume, specify the verified submission_id of the existing draft. Do not retry a submitted review.
