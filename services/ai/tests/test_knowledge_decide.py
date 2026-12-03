"""Pure ingest decisions against the stored source row (no database)."""

from hexta_ai.knowledge.models import KnowledgeInput
from hexta_ai.knowledge.service import decide


def doc(revision=5, body="Áo thun basic.", **attributes):
    return KnowledgeInput(source_type="product", source_id="ao", source_revision=revision, title="Áo Thun Basic",
                          body=body, attributes={"price": "150000", **attributes})


def row(document, model="m"):
    return {"source_revision": document.source_revision, "content_hash": document.content_hash(),
            "attributes": document.attributes, "embedding_model": model, "deleted": False, "chunk_count": 1}


def test_same_revision_with_more_attributes_updates_them():
    stored = row(doc())
    # A re-sync after Go started sending the single variant's name carries the same revision.
    assert decide(stored, doc(variant="Combo 5 đôi"), "m") == "attributes_updated"
    assert decide(stored, doc(), "m") == "unchanged"
    assert decide(stored, doc(), "other-model") == "updated"
    # Changed text still needs a newer revision.
    assert decide(stored, doc(body="Áo thun cotton."), "m") == "stale"
    assert decide(stored, doc(revision=4, variant="x"), "m") == "stale"
