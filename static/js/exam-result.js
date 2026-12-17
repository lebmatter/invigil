// Result page: the share buttons (<div class="share-section"
// x-data="resultShare()">). SHARE_DATA is set by the page.
function resultShare() {
	function fill(template) {
		return template
			.replace(/{candidate_name}/g, SHARE_DATA.candidateName)
			.replace(/{score}/g, SHARE_DATA.score)
			.replace(/{max_score}/g, SHARE_DATA.maxScore)
			.replace(/{exam_name}/g, SHARE_DATA.examName)
			.replace(/{status}/g, SHARE_DATA.status);
	}

	return {
		linkedIn() {
			const url = "https://www.linkedin.com/shareArticle?mini=true"
				+ "&url=" + encodeURIComponent(SHARE_DATA.url)
				+ "&summary=" + encodeURIComponent(fill(SHARE_DATA.linkedinTemplate));
			window.open(url, "_blank", "width=600,height=500");
		},

		x() {
			const url = "https://twitter.com/intent/tweet"
				+ "?text=" + encodeURIComponent(fill(SHARE_DATA.xTemplate))
				+ "&url=" + encodeURIComponent(SHARE_DATA.url);
			window.open(url, "_blank", "width=600,height=400");
		},
	};
}
