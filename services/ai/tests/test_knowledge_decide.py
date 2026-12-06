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


def test_tags_are_normalized_and_a_tag_change_updates_without_reembedding():
    tagged = KnowledgeInput(source_type="document", source_id="d", source_revision=1, title="Đổi trả", body="7 ngày.",
                            tags=["Giày ", "chính  Sách", "giày", ""])
    assert tagged.tags == ["chính sách", "giày"]
    stored = row(doc()) | {"tags": []}
    assert decide(stored, doc().model_copy(update={"tags": ["giày"]}), "m") == "attributes_updated"
    assert decide(stored | {"tags": ["giày"]}, doc().model_copy(update={"tags": ["giày"]}), "m") == "unchanged"
    # Rows written before tags existed have none.
    assert decide(row(doc()), doc(), "m") == "unchanged"
