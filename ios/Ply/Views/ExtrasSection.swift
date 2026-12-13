import SwiftUI

/// A title's extras (docs/M14-EXTRAS.md, "Clients"): one group per type, each row playing its file
/// in ply's player, as the web's Extras section does. A title with none has no section at all.
struct ExtrasSection: View {
    let titleId: Int64

    @Environment(Connection.self) private var connection
    @Environment(AppModel.self) private var model
    @Environment(PlaybackScene.self) private var playbackScene
    @State private var list: TitleExtras?

    private var groups: [ExtraGroup] { list?.groups ?? [] }

    var body: some View {
        Group {
            if !groups.isEmpty {
                VStack(alignment: .leading, spacing: PlyDesign.sectionHeaderSpacing) {
                    Text("Extras").font(.title3.bold())
                    ForEach(groups) { group in
                        VStack(alignment: .leading, spacing: 0) {
                            // As on the web: the heading matters only when there is more than one type.
                            if groups.count > 1 {
                                Text(group.label)
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundStyle(.secondary)
                                    .padding(.bottom, PlyDesign.detailRowVerticalPadding)
                            }
                            ForEach(group.items) { extra in
                                Button {
                                    play(extra)
                                } label: {
                                    DetailRowContent(
                                        systemImage: "play.fill",
                                        title: extra.name,
                                        value: rowValue(extra)
                                    )
                                    .lineLimit(1)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                .padding(.horizontal, PlyDesign.contentHorizontalPadding)
            }
        }
        .task(id: "\(titleId) \(connection.library.generation)") { await load() }
    }

    /// The season (a series' extra's) and the duration, as the web's rows show them.
    private func rowValue(_ extra: LocalExtra) -> String {
        Format.facts(
            ExtraLabels.season(extra.season),
            extra.durationSec > 0 ? Format.runtime(extra.durationSec) : nil
        )
    }

    private func play(_ extra: LocalExtra) {
        // An extra starts from the beginning every time, as a trailer does.
        model.play(PlayRequest(itemId: extra.itemId, startSec: 0), in: playbackScene)
    }

    private func load() async {
        list = try? await connection.api.extras(titleId: titleId)
    }
}
